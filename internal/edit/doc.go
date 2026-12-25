// Package edit provides the document model and undo/redo history for
// `shellshot edit`.
package edit

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/mikelorant/shellshot/internal/export/spanplan"
	"github.com/mikelorant/shellshot/internal/recording/bin/event"
	"github.com/mikelorant/shellshot/internal/recording/bin/head"
	"github.com/mikelorant/shellshot/internal/recording/spans"
)

// MetaTrimInKey and MetaTrimOutKey are the ancillary head.Meta keys used to
// persist dedicated trim bounds as base-10 integer nanoseconds (matching
// time.Duration and bin.Event.At), strictly separate from SpanHidden spans.
// A key is omitted when its bound is unset (0).
const (
	MetaTrimInKey  = head.MetaTrimInKey
	MetaTrimOutKey = head.MetaTrimOutKey
)

var (
	// ErrEmptyRange is returned when a range operation has no length after clamping.
	ErrEmptyRange = errors.New("edit: empty range")
	// ErrCannotSplit is returned when SplitAt is called outside the interior of any span.
	ErrCannotSplit = errors.New("edit: nothing to split at playhead")
	// ErrSpanNotFound is returned when no span matches the requested ID.
	ErrSpanNotFound = errors.New("edit: span not found")
	// ErrInvalidName is returned when a span name exceeds MaxSpanName or is invalid UTF-8.
	ErrInvalidName = errors.New("edit: invalid span name")
	// ErrSceneOverlap is returned when adding a scene whose range overlaps an existing scene.
	ErrSceneOverlap = errors.New("edit: scene overlaps existing scene")
	// ErrSceneDuplicate is returned when adding a scene whose name matches an existing scene.
	ErrSceneDuplicate = errors.New("edit: scene name already exists")
)

// Trim stores dedicated recording trim bounds in nanoseconds (time.Duration),
// independent of user SpanHidden spans. Zero values mean unset (start/end of
// the recording).
type Trim struct {
	In  time.Duration
	Out time.Duration
}

// IsZero reports whether both trim bounds are unset.
func (t Trim) IsZero() bool { return t.In == 0 && t.Out == 0 }

// EffectiveOut returns t.Out when set (> 0 and < dur), otherwise dur.
func (t Trim) EffectiveOut(dur time.Duration) time.Duration {
	if dur <= 0 {
		return 0
	}
	if t.Out > 0 && t.Out < dur {
		return t.Out
	}
	return dur
}

// SpanItem represents one scene or hidden span inside a Doc. Hints are
// preserved verbatim across edits; v1 does not edit hints.
type SpanItem struct {
	ID     uint64
	Type   event.SpanType
	Name   string
	Parent uint64
	Hints  event.SpanHints
	Start  time.Duration
	End    time.Duration
}

// Duration returns End - Start.
func (s SpanItem) Duration() time.Duration { return s.End - s.Start }

// Equal reports whether two SpanItem values are identical.
func (s SpanItem) Equal(other SpanItem) bool {
	return s.ID == other.ID &&
		s.Type == other.Type &&
		s.Name == other.Name &&
		s.Parent == other.Parent &&
		s.Hints == other.Hints &&
		s.Start == other.Start &&
		s.End == other.End
}

// State is an immutable-by-convention snapshot of editable Doc state used by
// History for undo/redo and gesture coalescing.
type State struct {
	Trim  Trim
	Spans []SpanItem
}

// Equal reports whether s and other hold identical trim bounds and spans.
func (s State) Equal(other State) bool {
	if s.Trim != other.Trim || len(s.Spans) != len(other.Spans) {
		return false
	}
	for i := range s.Spans {
		if !s.Spans[i].Equal(other.Spans[i]) {
			return false
		}
	}
	return true
}

// Doc holds the editable state of one .shot recording: dedicated Trim metadata
// and normalized scene/hidden spans.
type Doc struct {
	Duration time.Duration
	Tail     *spanplan.Tail
	Trim     Trim
	Spans    []SpanItem
	Rev      int
	SavedRev int
}

// NewDoc constructs a Doc from recording duration, optional tail info,
// dedicated trim metadata, and scanned spans, normalizes the document, and
// merges touching hidden spans sharing the same parent.
func NewDoc(duration time.Duration, tail *spanplan.Tail, trim Trim, found []spans.Span) *Doc {
	items := make([]SpanItem, 0, len(found))
	for _, s := range found {
		items = append(items, SpanItem{
			ID:     s.ID,
			Type:   s.Type,
			Name:   s.Name,
			Parent: s.Parent,
			Hints:  s.Hints,
			Start:  s.Start,
			End:    s.End,
		})
	}
	d := &Doc{
		Duration: max(0, duration),
		Tail:     tail,
		Trim:     trim,
		Spans:    items,
	}
	d.Normalize()
	if mergeTouchingHiddens(d) {
		d.Normalize()
	}
	return d
}

// Dirty reports whether the document has uncommitted or unsaved revisions
// relative to SavedRev.
func (d *Doc) Dirty() bool { return d.Rev != d.SavedRev }

// MarkSaved records the current revision as saved.
func (d *Doc) MarkSaved() { d.SavedRev = d.Rev }

// Snapshot returns a deep copy of the document's editable Trim and Spans.
func (d *Doc) Snapshot() State {
	return State{
		Trim:  d.Trim,
		Spans: slices.Clone(d.Spans),
	}
}

// Restore replaces Trim and Spans with a clone of s.
func (d *Doc) Restore(s State) {
	d.Trim = s.Trim
	d.Spans = slices.Clone(s.Spans)
}

// SetTrimIn sets the dedicated Trim.In bound, clamped to [0, effectiveOut-1] so
// a non-empty trim window is always preserved. It does not mutate user
// SpanHidden spans.
func (d *Doc) SetTrimIn(t time.Duration) {
	if d.Duration <= 0 {
		d.Trim = Trim{}
		return
	}
	d.normalizeTrim()
	limit := d.Trim.EffectiveOut(d.Duration) - 1
	if limit < 0 {
		limit = 0
	}
	d.Trim.In = clampDuration(t, 0, limit)
}

// SetTrimOut sets the dedicated Trim.Out bound. Values >= Duration clear Out
// (0 means untrimmed end); values <= 0 clear Out when Trim.In is 0 and
// otherwise clamp to Trim.In+1 so a non-empty trim window is preserved. It does
// not mutate user SpanHidden spans.
func (d *Doc) SetTrimOut(t time.Duration) {
	if d.Duration <= 0 {
		d.Trim = Trim{}
		return
	}
	d.normalizeTrim()
	if t >= d.Duration {
		d.Trim.Out = 0
		return
	}
	if t <= 0 && d.Trim.In == 0 {
		d.Trim.Out = 0
		return
	}
	lo := d.Trim.In + 1
	if lo >= d.Duration {
		d.Trim.Out = 0
		return
	}
	if t < lo {
		t = lo
	}
	d.Trim.Out = t
}

// ClearTrim removes both dedicated trim bounds without modifying any spans.
func (d *Doc) ClearTrim() {
	d.Trim = Trim{}
}

// HideRange marks [start, end] as hidden, merging any existing SpanHidden
// spans that overlap or touch [start, end]. Resulting hidden spans are split
// across scene boundaries so the document always satisfies spans.Scan rules.
// Reversed bounds are swapped; ranges empty after clamping return ErrEmptyRange.
func (d *Doc) HideRange(start, end time.Duration) error {
	start = clampDuration(start, 0, d.Duration)
	end = clampDuration(end, 0, d.Duration)
	if start > end {
		start, end = end, start
	}
	if end <= start {
		return ErrEmptyRange
	}

	merged := SpanItem{Type: event.SpanHidden, Start: start, End: end}
	var kept []SpanItem
	hasMerged := false
	var firstStart time.Duration
	for _, s := range d.Spans {
		if s.Type != event.SpanHidden {
			kept = append(kept, s)
			continue
		}
		if s.End >= merged.Start && s.Start <= merged.End {
			if !hasMerged || s.Start < firstStart {
				hasMerged = true
				firstStart = s.Start
				if s.Name != "" {
					merged.Name = s.Name
				}
				if s.Hints != (event.SpanHints{}) {
					merged.Hints = s.Hints
				}
			} else {
				if merged.Name == "" && s.Name != "" {
					merged.Name = s.Name
				}
				if merged.Hints == (event.SpanHints{}) && s.Hints != (event.SpanHints{}) {
					merged.Hints = s.Hints
				}
			}
			merged.Start = min(merged.Start, s.Start)
			merged.End = max(merged.End, s.End)
			continue
		}
		kept = append(kept, s)
	}
	kept = append(kept, merged)
	d.Spans = kept
	d.Normalize()
	return nil
}

// Unhide subtracts [start, end] from all overlapping SpanHidden spans. A hidden
// span strictly containing [start, end] is split into two spans preserving its
// Name and Hints. Scene spans are untouched.
func (d *Doc) Unhide(start, end time.Duration) error {
	start = clampDuration(start, 0, d.Duration)
	end = clampDuration(end, 0, d.Duration)
	if start > end {
		start, end = end, start
	}
	if end <= start {
		return ErrEmptyRange
	}

	out := make([]SpanItem, 0, len(d.Spans))
	for _, s := range d.Spans {
		if s.Type != event.SpanHidden || s.End <= start || s.Start >= end {
			out = append(out, s)
			continue
		}
		if s.Start < start {
			left := s
			left.End = start
			out = append(out, left)
		}
		if s.End > end {
			right := s
			right.Start = end
			out = append(out, right)
		}
	}
	d.Spans = out
	d.Normalize()
	return nil
}

// SplitAt splits the innermost span strictly containing t (preferring a
// SpanHidden over an enclosing SpanScene) into [Start, t] and [t, End],
// preserving Name and Hints on both halves. Returns ErrCannotSplit when t is
// not strictly inside any span.
func (d *Doc) SplitAt(t time.Duration) error {
	target := -1
	for i, s := range d.Spans {
		if s.Type == event.SpanHidden && s.Start < t && t < s.End {
			target = i
			break
		}
	}
	if target < 0 {
		for i, s := range d.Spans {
			if s.Type == event.SpanScene && s.Start < t && t < s.End {
				target = i
				break
			}
		}
	}
	if target < 0 {
		return ErrCannotSplit
	}

	orig := d.Spans[target]
	left := orig
	left.End = t
	right := orig
	right.Start = t

	d.Spans[target] = left
	d.Spans = append(d.Spans, right)
	d.Normalize()
	return nil
}

// AddScene inserts a new named SpanScene covering [start, end] after
// validating range bounds, name rules, non-overlap with existing scenes, and
// name uniqueness among existing scenes.
// Out-of-range end values are clamped to d.Duration (matching HideRange).
// Hidden spans crossing the new scene boundaries are split and linked by
// Normalize. It returns the normalized SpanItem with its assigned ID.
func (d *Doc) AddScene(start, end time.Duration, name string) (SpanItem, error) {
	if start < 0 || end <= start {
		return SpanItem{}, ErrEmptyRange
	}
	start = clampDuration(start, 0, d.Duration)
	end = clampDuration(end, 0, d.Duration)
	if end <= start {
		return SpanItem{}, ErrEmptyRange
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return SpanItem{}, fmt.Errorf("%w: empty scene name", ErrInvalidName)
	}
	if err := validateSpanName(name); err != nil {
		return SpanItem{}, err
	}
	if d.sceneOverlaps(start, end) {
		return SpanItem{}, ErrSceneOverlap
	}
	if d.sceneNameExists(name) {
		return SpanItem{}, ErrSceneDuplicate
	}
	var maxID uint64
	for _, s := range d.Spans {
		if s.ID > maxID {
			maxID = s.ID
		}
	}
	d.Spans = append(d.Spans, SpanItem{
		ID:    maxID + 1,
		Type:  event.SpanScene,
		Name:  name,
		Start: start,
		End:   end,
	})
	d.Normalize()
	for _, s := range d.Spans {
		if s.Type == event.SpanScene && s.Start == start && s.End == end {
			return s, nil
		}
	}
	return SpanItem{}, ErrSpanNotFound
}

// DeleteScene removes the SpanScene with the given ID and normalizes the
// document so any nested SpanHidden spans remain intact with Parent reset to 0.
// Non-scene spans are rejected without mutation.
func (d *Doc) DeleteScene(id uint64) error {
	idx := -1
	for i := range d.Spans {
		if d.Spans[i].ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		return ErrSpanNotFound
	}
	if d.Spans[idx].Type != event.SpanScene {
		return fmt.Errorf("edit: span %d is not a scene", id)
	}
	d.Spans = slices.Delete(d.Spans, idx, idx+1)
	d.Normalize()
	return nil
}

func (d *Doc) sceneOverlaps(start, end time.Duration) bool {
	for _, s := range d.Spans {
		if s.Type == event.SpanScene && start < s.End && end > s.Start {
			return true
		}
	}
	return false
}

func (d *Doc) sceneNameExists(name string) bool {
	for _, s := range d.Spans {
		if s.Type == event.SpanScene && s.Name == name {
			return true
		}
	}
	return false
}

func validateSpanName(name string) error {
	if len(name) > event.MaxSpanName {
		return fmt.Errorf("%w: %d bytes, max %d", ErrInvalidName, len(name), event.MaxSpanName)
	}
	if !utf8.ValidString(name) {
		return fmt.Errorf("%w: invalid UTF-8", ErrInvalidName)
	}
	return nil
}

// Rename updates the name of the span with the given ID after validating UTF-8
// and event.MaxSpanName.
func (d *Doc) Rename(id uint64, name string) error {
	if err := validateSpanName(name); err != nil {
		return err
	}
	for i := range d.Spans {
		if d.Spans[i].ID == id {
			d.Spans[i].Name = name
			return nil
		}
	}
	return ErrSpanNotFound
}

// Normalize clamps Trim and Spans to [0, Duration], drops empty/unknown spans,
// enforces non-overlapping scenes, merges strictly overlapping hidden spans
// (preserving touching hidden spans created by SplitAt), splits hidden spans
// across scene boundaries, sorts in begin order, assigns sequential 1-based IDs,
// and recomputes Parent IDs so Spans satisfy spans.Scan invariants.
func (d *Doc) Normalize() {
	if d.Duration < 0 {
		d.Duration = 0
	}
	d.normalizeTrim()

	var scenes, hiddens []SpanItem
	for _, s := range d.Spans {
		if s.Type != event.SpanScene && s.Type != event.SpanHidden {
			continue
		}
		s.Start = clampDuration(s.Start, 0, d.Duration)
		s.End = clampDuration(s.End, 0, d.Duration)
		if s.End <= s.Start {
			continue
		}
		s.Parent = 0
		if s.Type == event.SpanScene {
			scenes = append(scenes, s)
		} else {
			hiddens = append(hiddens, s)
		}
	}

	// Sort and de-overlap scenes in begin order.
	slices.SortStableFunc(scenes, func(a, b SpanItem) int {
		if c := cmp.Compare(a.Start, b.Start); c != 0 {
			return c
		}
		if c := cmp.Compare(a.End, b.End); c != 0 {
			return c
		}
		return cmp.Compare(a.ID, b.ID)
	})
	var normScenes []SpanItem
	for _, sc := range scenes {
		if n := len(normScenes); n > 0 && sc.Start < normScenes[n-1].End {
			sc.Start = normScenes[n-1].End
			if sc.End <= sc.Start {
				continue
			}
		}
		normScenes = append(normScenes, sc)
	}

	// Sort hidden spans and merge strictly overlapping spans only (touching
	// spans stay distinct so SplitAt results are preserved).
	slices.SortStableFunc(hiddens, func(a, b SpanItem) int {
		if c := cmp.Compare(a.Start, b.Start); c != 0 {
			return c
		}
		if c := cmp.Compare(a.End, b.End); c != 0 {
			return c
		}
		return cmp.Compare(a.ID, b.ID)
	})
	var mergedHiddens []SpanItem
	for _, h := range hiddens {
		if n := len(mergedHiddens); n > 0 && h.Start < mergedHiddens[n-1].End {
			prev := &mergedHiddens[n-1]
			prev.End = max(prev.End, h.End)
			if prev.Name == "" && h.Name != "" {
				prev.Name = h.Name
			}
			if prev.Hints == (event.SpanHints{}) && h.Hints != (event.SpanHints{}) {
				prev.Hints = h.Hints
			}
			continue
		}
		mergedHiddens = append(mergedHiddens, h)
	}

	// Split any hidden span that crosses a scene boundary so each piece is
	// either fully inside one scene or completely outside all scenes.
	var splitHiddens []SpanItem
	for _, h := range mergedHiddens {
		splitHiddens = append(splitHiddens, splitHiddenAtScenes(h, normScenes)...)
	}

	// Combine in begin order (scene before hidden on equal Start).
	out := make([]SpanItem, 0, len(normScenes)+len(splitHiddens))
	out = append(out, normScenes...)
	out = append(out, splitHiddens...)
	slices.SortStableFunc(out, func(a, b SpanItem) int {
		if c := cmp.Compare(a.Start, b.Start); c != 0 {
			return c
		}
		if a.Type != b.Type {
			if a.Type == event.SpanScene {
				return -1
			}
			return 1
		}
		return cmp.Compare(a.End, b.End)
	})

	// Assign sequential 1-based IDs and link hidden spans to their enclosing scene.
	var activeSceneID uint64
	var activeSceneEnd time.Duration
	for i := range out {
		out[i].ID = uint64(i + 1)
		if out[i].Type == event.SpanScene {
			activeSceneID = out[i].ID
			activeSceneEnd = out[i].End
			out[i].Parent = 0
			continue
		}
		if activeSceneID != 0 && out[i].End <= activeSceneEnd {
			out[i].Parent = activeSceneID
		} else {
			out[i].Parent = 0
		}
	}
	d.Spans = out
}

// KeptDuration returns the recording duration remaining after removing both
// dedicated Trim bounds and user SpanHidden spans (via spanplan.Build, with
// overlapping skip intervals merged first so timeline.FlattenSegments never
// sees partially overlapping ranges). It never mutates d.Spans.
func (d *Doc) KeptDuration() time.Duration {
	if d.Duration <= 0 {
		return 0
	}
	in := clampDuration(d.Trim.In, 0, d.Duration)
	out := d.Trim.EffectiveOut(d.Duration)
	if out <= in {
		return 0
	}

	type interval struct{ start, end time.Duration }
	raw := make([]interval, 0, len(d.Spans)+2)
	for _, s := range d.Spans {
		if s.Type != event.SpanHidden || s.End <= s.Start {
			continue
		}
		raw = append(raw, interval{s.Start, s.End})
	}
	if in > 0 {
		raw = append(raw, interval{0, in})
	}
	if out < d.Duration {
		raw = append(raw, interval{out, d.Duration})
	}
	if len(raw) == 0 {
		return d.Duration
	}

	// Merge overlapping or touching skip intervals before calling spanplan.Build,
	// because timeline.FlattenSegments rejects partially overlapping ranges.
	slices.SortFunc(raw, func(a, b interval) int {
		if c := cmp.Compare(a.start, b.start); c != 0 {
			return c
		}
		return cmp.Compare(a.end, b.end)
	})
	combined := make([]spans.Span, 0, len(raw))
	cur := raw[0]
	for _, r := range raw[1:] {
		if r.start <= cur.end {
			cur.end = max(cur.end, r.end)
			continue
		}
		combined = append(combined, spans.Span{
			ID:    uint64(len(combined) + 1),
			Type:  event.SpanHidden,
			Start: cur.start,
			End:   cur.end,
		})
		cur = r
	}
	combined = append(combined, spans.Span{
		ID:    uint64(len(combined) + 1),
		Type:  event.SpanHidden,
		Start: cur.start,
		End:   cur.end,
	})

	plan, err := spanplan.Build(combined, spanplan.Options{
		IgnoreHints: true,
		ShowHidden:  false,
		Tail:        d.Tail,
	})
	if err != nil {
		panic(fmt.Sprintf("edit: spanplan.Build on merged skip intervals: %v", err))
	}
	var skipped time.Duration
	for _, seg := range plan.Segments {
		if !seg.Skip {
			continue
		}
		from := clampDuration(seg.From, 0, d.Duration)
		to := clampDuration(seg.To, 0, d.Duration)
		if to > from {
			skipped += to - from
		}
	}
	return max(0, d.Duration-skipped)
}

func (d *Doc) normalizeTrim() {
	if d.Duration <= 0 {
		d.Trim = Trim{}
		return
	}
	d.Trim.In = clampDuration(d.Trim.In, 0, d.Duration)
	if d.Trim.Out <= 0 || d.Trim.Out >= d.Duration {
		d.Trim.Out = 0
		return
	}
	if d.Trim.In > d.Trim.Out {
		d.Trim.In = d.Trim.Out
	}
}

// mergeTouchingHiddens merges adjacent SpanHidden entries that share the same
// Parent and touch at an exact boundary (s.Start == prev.End). Earlier non-empty
// Name and non-zero Hints win, matching Normalize. It is called on load in
// NewDoc so SplitAt halves created later survive subsequent Normalize calls.
func mergeTouchingHiddens(d *Doc) bool {
	if len(d.Spans) < 2 {
		return false
	}
	out := make([]SpanItem, 0, len(d.Spans))
	merged := false
	for _, s := range d.Spans {
		if n := len(out); n > 0 &&
			s.Type == event.SpanHidden && out[n-1].Type == event.SpanHidden &&
			s.Parent == out[n-1].Parent && s.Start == out[n-1].End {
			prev := &out[n-1]
			prev.End = s.End
			if prev.Name == "" && s.Name != "" {
				prev.Name = s.Name
			}
			if prev.Hints == (event.SpanHints{}) && s.Hints != (event.SpanHints{}) {
				prev.Hints = s.Hints
			}
			merged = true
			continue
		}
		out = append(out, s)
	}
	if merged {
		d.Spans = out
	}
	return merged
}

func splitHiddenAtScenes(h SpanItem, scenes []SpanItem) []SpanItem {
	var parts []SpanItem
	cur := h.Start
	for _, sc := range scenes {
		if sc.End <= cur {
			continue
		}
		if sc.Start >= h.End {
			break
		}
		if cur < sc.Start {
			p := h
			p.Start, p.End = cur, min(sc.Start, h.End)
			parts = append(parts, p)
			cur = p.End
		}
		if cur < h.End {
			p := h
			p.Start, p.End = cur, min(sc.End, h.End)
			parts = append(parts, p)
			cur = p.End
		}
		if cur >= h.End {
			break
		}
	}
	if cur < h.End {
		p := h
		p.Start, p.End = cur, h.End
		parts = append(parts, p)
	}
	return parts
}

func clampDuration(v, lo, hi time.Duration) time.Duration {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
