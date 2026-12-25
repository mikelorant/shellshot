// Package spanplan turns the scenes and hidden spans of a recording (see
// package spans) into what an export needs: timeline segments that apply the
// scene hints and cut out hidden spans, and the recording times at which the
// frames stage must emit a forced frame.
//
// It is pure: it imports only the span, event and timeline packages.
//
// A recording without spans yields an empty Plan, which leaves the export
// exactly as it would be without this package.
package spanplan

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/mikelorant/shellshot/internal/export/timeline"
	"github.com/mikelorant/shellshot/internal/recording/bin/event"
	"github.com/mikelorant/shellshot/internal/recording/spans"
)

// Tail describes the end of a recording so Build can recognize a trailing
// hidden span: one with no visible event (non-empty output or resize) after it
// before EOF.
type Tail struct {
	// HasVisible reports whether the recording contains any visible event.
	HasVisible bool
	// LastVisible is the timestamp of the last visible event.
	LastVisible time.Duration
	// LastEvent is the timestamp of the last event of any kind (such as EXIT
	// or a final SPAN end).
	LastEvent time.Duration
}

// Options says which parts of the spans to leave out of the plan.
type Options struct {
	// Scene, when non-empty, restricts the plan to the single named scene
	// [Start, End). Time before Start and at or after End is skipped, while
	// IgnoreHints, ShowHidden and the explicit flag overrides still apply
	// inside that scene. A missing, duplicate or empty scene (End <= Start) is an error.
	Scene string
	// IgnoreHints drops every scene hint (--no-hints). Hidden spans are still
	// cut out.
	IgnoreHints bool
	// ShowHidden renders hidden spans like any other time (--show-hidden).
	ShowHidden bool
	// FlagSpeed, FlagIdleLimit and FlagHold report that the matching export
	// flag was given explicitly. It then applies to the whole recording and
	// beats the hint of the same name, so that hint is dropped from the
	// segments.
	FlagSpeed, FlagIdleLimit, FlagHold bool
	// Tail, when non-nil, lets Build extend a trailing hidden span past
	// LastEvent and drop end boundaries after its Start so the post-hidden
	// screen is not emitted as the final frame. Leave nil when the full event
	// log is not known.
	Tail *Tail
	// TrimIn and TrimOut are dedicated recording trim bounds from head.Meta
	// (shellshot.trim_in_ns / shellshot.trim_out_ns). Zero means unset.
	// Trim is independent of IgnoreHints and ShowHidden: it always skips
	// [0, TrimIn) and [TrimOut, end] when set.
	TrimIn  time.Duration
	TrimOut time.Duration
}

// Plan is the export view of a recording's spans.
type Plan struct {
	// Segments is sorted and non-overlapping, for timeline.Options.Segments.
	Segments []timeline.Segment
	// Boundaries is the sorted, de-duplicated begin and end time of every span
	// that has a segment, for frames.Options.Boundaries. The screen at those
	// times is forced into the frame stream so the first frame after a hidden
	// span shows the post-span screen and a scene hold lands on the scene's
	// last screen. Boundaries strictly after the start of a trailing hidden
	// span (when Options.Tail is set) are omitted.
	Boundaries []time.Duration
	// HasScene reports whether Options.Scene restricted the plan to the
	// recording-clock range [SceneFrom, SceneTo), intersected with any active
	// dedicated trim bounds (empty when trim lies outside the scene).
	HasScene           bool
	SceneFrom, SceneTo time.Duration
}

// Build plans found, the spans of one recording in begin order.
//
// A scene becomes a segment carrying its speed, idle and hold hints (speed
// hints are milli-x). A hidden span becomes a Skip segment; it carries no
// hints. A span that would change nothing (a scene without usable hints, a
// hidden span under ShowHidden, an empty span) contributes neither a segment
// nor boundaries. Nested spans are flattened with timeline.FlattenSegments.
//
// When o.Scene is non-empty, only the matching named scene and hidden spans
// clipped to [Start, End) are planned; time before Start and at or after End
// is skipped so output stays within [Start, End). A missing, duplicate or
// empty scene (End <= Start) returns an error.
//
// When o.Tail is set and no visible event occurs after the last hidden span
// ends, that Skip segment is extended just past o.Tail.LastEvent (carrying any
// Hold from segments after it) and boundaries strictly after its Start are
// dropped. This prevents a forced end boundary, grid rounding, or a trailing
// non-visible event (such as EXIT) from leaking the post-hidden screen as the
// final frame.
func Build(found []spans.Span, o Options) (Plan, error) {
	if o.Scene != "" {
		return buildScene(found, o)
	}
	var (
		ranges        []timeline.Segment
		boundaries    []time.Duration
		hasHidden     bool
		lastHiddenEnd time.Duration
	)
	for _, s := range found {
		if s.End <= s.Start {
			continue
		}
		switch s.Type {
		case event.SpanHidden:
			if o.ShowHidden {
				continue
			}
			ranges = append(ranges, timeline.Segment{From: s.Start, To: s.End, Skip: true})
			boundaries = append(boundaries, s.Start, s.End)
			hasHidden = true
			lastHiddenEnd = max(lastHiddenEnd, s.End)
		case event.SpanScene:
			seg, ok := sceneSegment(s, o)
			if !ok {
				continue
			}
			ranges = append(ranges, seg)
			boundaries = append(boundaries, seg.From, seg.To)
		}
	}
	plan, err := finalizePlan(ranges, boundaries, hasHidden, lastHiddenEnd, o.Tail)
	if err != nil {
		return Plan{}, err
	}
	if o.TrimIn > 0 || o.TrimOut > 0 {
		plan.Segments, plan.Boundaries = applyTrim(plan.Segments, plan.Boundaries, o.TrimIn, o.TrimOut, o.Tail)
	}
	return plan, nil
}

func buildScene(found []spans.Span, o Options) (Plan, error) {
	target, err := selectScene(found, o.Scene)
	if err != nil {
		return Plan{}, err
	}
	var (
		ranges        []timeline.Segment
		boundaries    []time.Duration
		hasHidden     bool
		lastHiddenEnd time.Duration
	)
	if seg, ok := sceneSegment(target, o); ok {
		ranges = append(ranges, seg)
		boundaries = append(boundaries, seg.From, seg.To)
	}
	if !o.ShowHidden {
		for _, s := range found {
			if s.Type != event.SpanHidden {
				continue
			}
			from := max(s.Start, target.Start)
			to := min(s.End, target.End)
			if to <= from {
				continue
			}
			ranges = append(ranges, timeline.Segment{From: from, To: to, Skip: true})
			boundaries = append(boundaries, from, to)
			hasHidden = true
			lastHiddenEnd = max(lastHiddenEnd, to)
		}
	}
	plan, err := finalizePlan(ranges, boundaries, hasHidden, lastHiddenEnd, o.Tail)
	if err != nil {
		return Plan{}, err
	}
	plan.Segments, plan.Boundaries = restrictToScene(plan.Segments, plan.Boundaries, target.Start, target.End, o.Tail)
	sceneFrom, sceneTo := target.Start, target.End
	if trimIn, trimOut, ok := normalizeTrim(o.TrimIn, o.TrimOut); ok {
		plan.Segments, plan.Boundaries = applySceneTrim(plan.Segments, plan.Boundaries, target.End, trimIn, trimOut, o.Tail)
		sceneFrom, sceneTo = clipWindow(target.Start, target.End, trimIn, trimOut)
	}
	plan.HasScene, plan.SceneFrom, plan.SceneTo = true, sceneFrom, sceneTo
	return plan, nil
}

func finalizePlan(ranges []timeline.Segment, boundaries []time.Duration, hasHidden bool, lastHiddenEnd time.Duration, tail *Tail) (Plan, error) {
	segments, err := timeline.FlattenSegments(ranges)
	if err != nil {
		return Plan{}, err
	}
	boundaries = sortedUnique(boundaries)
	if tail != nil && hasHidden {
		segments, boundaries = trimTrailingHidden(segments, boundaries, lastHiddenEnd, *tail)
	}
	return Plan{Segments: segments, Boundaries: boundaries}, nil
}

func sceneSegment(s spans.Span, o Options) (timeline.Segment, bool) {
	if o.IgnoreHints {
		return timeline.Segment{}, false
	}
	seg := timeline.Segment{From: s.Start, To: s.End}
	if !o.FlagSpeed && s.Hints.Speed > 0 {
		seg.Speed = float64(s.Hints.Speed) / 1000
	}
	if !o.FlagIdleLimit {
		seg.IdleLimit = s.Hints.Idle
	}
	if !o.FlagHold {
		seg.Hold = s.Hints.Hold
	}
	if seg.Speed == 0 && seg.IdleLimit == 0 && seg.Hold == 0 {
		return timeline.Segment{}, false
	}
	return seg, true
}

func selectScene(found []spans.Span, name string) (spans.Span, error) {
	var (
		matches  []spans.Span
		hasScene bool
		names    []string
		seen     = map[string]bool{}
	)
	for _, s := range found {
		if s.Type != event.SpanScene {
			continue
		}
		hasScene = true
		if s.Name != "" && !seen[s.Name] {
			seen[s.Name] = true
			names = append(names, s.Name)
		}
		if s.Name == name {
			matches = append(matches, s)
		}
	}
	switch len(matches) {
	case 0:
		if !hasScene {
			return spans.Span{}, fmt.Errorf("scene %q not found: recording has no scenes", name)
		}
		if len(names) == 0 {
			return spans.Span{}, fmt.Errorf("scene %q not found: recording has no named scenes", name)
		}
		return spans.Span{}, fmt.Errorf("scene %q not found (available scenes: %s)", name, strings.Join(names, ", "))
	case 1:
		s := matches[0]
		if s.End <= s.Start {
			return spans.Span{}, fmt.Errorf("scene %q is empty (%v to %v)", name, s.Start, s.End)
		}
		return s, nil
	default:
		return spans.Span{}, fmt.Errorf("scene %q matches %d scenes; scene name must be unique", name, len(matches))
	}
}

// restrictToScene wraps segments with Skip ranges for [0, start) and
// [end, suffixEnd) so output stays within [start, end). It runs after
// trimTrailingHidden so a trailing hidden span inside the scene keeps its
// Hold and dropped tail boundaries intact.
func restrictToScene(segments []timeline.Segment, boundaries []time.Duration, start, end time.Duration, tail *Tail) ([]timeline.Segment, []time.Duration) {
	if start > 0 {
		if len(segments) > 0 && isPlainSkip(segments[0]) && segments[0].From == start {
			segments[0].From = 0
			boundaries = slices.DeleteFunc(boundaries, func(b time.Duration) bool { return b == start })
		} else {
			segments = append([]timeline.Segment{{From: 0, To: start, Skip: true}}, segments...)
			boundaries = append(boundaries, start)
		}
	}
	alreadySkippedPastEnd := len(segments) > 0 && segments[len(segments)-1].Skip && segments[len(segments)-1].To > end
	if !alreadySkippedPastEnd && end < math.MaxInt64 {
		suffixEnd := time.Duration(math.MaxInt64)
		if tail != nil {
			last := tail.LastEvent
			if last < math.MaxInt64 {
				last++
			}
			suffixEnd = max(last, end+1)
		}
		if n := len(segments); n > 0 && isPlainSkip(segments[n-1]) && segments[n-1].To == end {
			segments[n-1].To = suffixEnd
			boundaries = slices.DeleteFunc(boundaries, func(b time.Duration) bool { return b == end })
		} else {
			segments = append(segments, timeline.Segment{From: end, To: suffixEnd, Skip: true})
			boundaries = append(boundaries, end)
		}
	}
	return segments, sortedUnique(boundaries)
}

func isPlainSkip(s timeline.Segment) bool {
	return s.Skip && s.Speed == 0 && s.IdleLimit == 0 && s.Hold == 0
}

// normalizeTrim clamps negative bounds to zero and reports whether an active
// trim range remains (at least one bound positive and not inverted).
func normalizeTrim(trimIn, trimOut time.Duration) (in, out time.Duration, ok bool) {
	if trimIn < 0 {
		trimIn = 0
	}
	if trimOut < 0 {
		trimOut = 0
	}
	if trimIn == 0 && trimOut == 0 {
		return 0, 0, false
	}
	if trimIn > 0 && trimOut > 0 && trimIn >= trimOut {
		return 0, 0, false
	}
	return trimIn, trimOut, true
}

// clipWindow intersects [start, end) with active [trimIn, trimOut) bounds. A
// zero bound leaves that side open. An empty intersection returns [start, start).
func clipWindow(start, end, trimIn, trimOut time.Duration) (from, to time.Duration) {
	from, to = start, end
	if trimIn > 0 {
		from = max(from, trimIn)
	}
	if trimOut > 0 {
		to = min(to, trimOut)
	}
	if to <= from {
		return start, start
	}
	return from, to
}

// applySceneTrim applies normalized trim bounds to a scene-restricted plan.
// trimTrailingHidden parks a scene's Hold on the extended tail Skip past
// sceneEnd; when TrimOut does not cut into the scene (and TrimIn leaves part
// of the scene before that tail), that Hold is restored on the kept Skip tail
// after applyTrim splits and merges adjacent skips.
func applySceneTrim(segments []timeline.Segment, boundaries []time.Duration, sceneEnd, trimIn, trimOut time.Duration, tail *Tail) ([]timeline.Segment, []time.Duration) {
	var parkedHold time.Duration
	if n := len(segments); n > 0 && trimOut >= sceneEnd {
		last := segments[n-1]
		if last.Skip && last.Hold > 0 && last.To > sceneEnd && trimIn < last.From {
			parkedHold = last.Hold
		}
	}
	segments, boundaries = applyTrim(segments, boundaries, trimIn, trimOut, tail)
	if parkedHold > 0 {
		for i := len(segments) - 1; i >= 0; i-- {
			s := &segments[i]
			if !s.Skip || s.From >= sceneEnd {
				continue
			}
			if s.Hold == 0 {
				s.Hold = parkedHold
			}
			break
		}
	}
	return segments, boundaries
}

// applyTrim overlays dedicated [0, trimIn) and [trimOut, end) Skip ranges onto
// already-flattened segments and adjusts forced frame boundaries without
// passing overlapping ranges back through timeline.FlattenSegments.
func applyTrim(segments []timeline.Segment, boundaries []time.Duration, trimIn, trimOut time.Duration, tail *Tail) ([]timeline.Segment, []time.Duration) {
	trimIn, trimOut, ok := normalizeTrim(trimIn, trimOut)
	if !ok {
		return segments, boundaries
	}

	if trimIn > 0 {
		segments = overlaySkip(segments, 0, trimIn)
		boundaries = slices.DeleteFunc(boundaries, func(b time.Duration) bool { return b < trimIn })
		boundaries = append(boundaries, trimIn)
	}
	if trimOut > 0 {
		skipTail := true
		trimOutEnd := time.Duration(math.MaxInt64)
		if tail != nil {
			if tail.LastEvent < trimOut {
				skipTail = false
			} else if tail.LastEvent < math.MaxInt64 {
				trimOutEnd = tail.LastEvent + 1
			}
		}
		if skipTail {
			segments = overlaySkip(segments, trimOut, trimOutEnd)
			boundaries = slices.DeleteFunc(boundaries, func(b time.Duration) bool { return b >= trimOut })
		}
	}
	return mergeAdjacentSkips(segments), sortedUnique(boundaries)
}

// overlaySkip marks [from, to) as Skip over sorted non-overlapping segments,
// splitting crossing segments and filling uncovered gaps. Hold on a segment
// whose To falls inside [from, to) is dropped because that end is trimmed out.
func overlaySkip(segments []timeline.Segment, from, to time.Duration) []timeline.Segment {
	if from >= to {
		return segments
	}
	out := make([]timeline.Segment, 0, len(segments)+1)
	cur := from
	for _, s := range segments {
		if s.To <= from {
			out = append(out, s)
			continue
		}
		if s.From >= to {
			if cur < to {
				out = append(out, timeline.Segment{From: cur, To: to, Skip: true})
				cur = to
			}
			out = append(out, s)
			continue
		}
		if s.From < from {
			out = append(out, timeline.Segment{
				From:      s.From,
				To:        from,
				Speed:     s.Speed,
				IdleLimit: s.IdleLimit,
				Skip:      s.Skip,
			})
		}
		if cur < s.From {
			out = append(out, timeline.Segment{From: cur, To: s.From, Skip: true})
		}
		skipStart := max(s.From, from)
		skipEnd := min(s.To, to)
		if skipStart < skipEnd {
			out = append(out, timeline.Segment{From: skipStart, To: skipEnd, Skip: true})
			cur = skipEnd
		}
		if s.To > to {
			out = append(out, timeline.Segment{
				From:      to,
				To:        s.To,
				Speed:     s.Speed,
				IdleLimit: s.IdleLimit,
				Hold:      s.Hold,
				Skip:      s.Skip,
			})
		}
	}
	if cur < to {
		out = append(out, timeline.Segment{From: cur, To: to, Skip: true})
	}
	return out
}

func mergeAdjacentSkips(segments []timeline.Segment) []timeline.Segment {
	if len(segments) < 2 {
		return segments
	}
	out := segments[:1]
	for _, s := range segments[1:] {
		prev := &out[len(out)-1]
		if prev.Skip && s.Skip && prev.Hold == 0 && s.Hold == 0 && prev.To == s.From {
			prev.To = s.To
			continue
		}
		out = append(out, s)
	}
	return out
}

// trimTrailingHidden extends the last Skip segment past tail.LastEvent (which
// matches timeline's half-open [From, To) semantics for frames stamped at
// lastEvent), folds any Hold from later segments onto it, and drops forced
// boundaries strictly after its Start. It is a no-op when a visible event
// occurred after lastHiddenEnd or tail.LastEvent precedes lastHiddenEnd.
func trimTrailingHidden(segments []timeline.Segment, boundaries []time.Duration, lastHiddenEnd time.Duration, tail Tail) ([]timeline.Segment, []time.Duration) {
	if tail.LastEvent < lastHiddenEnd || (tail.HasVisible && tail.LastVisible > lastHiddenEnd) {
		return segments, boundaries
	}
	lastSkip := -1
	for i := len(segments) - 1; i >= 0; i-- {
		if segments[i].Skip {
			lastSkip = i
			break
		}
	}
	if lastSkip < 0 {
		return segments, boundaries
	}
	for _, s := range segments[lastSkip+1:] {
		segments[lastSkip].Hold += s.Hold
	}
	end := tail.LastEvent
	if end < math.MaxInt64 {
		end++
	}
	if end > segments[lastSkip].To {
		segments[lastSkip].To = end
	}
	segments = segments[:lastSkip+1]
	cut := segments[lastSkip].From
	boundaries = slices.DeleteFunc(boundaries, func(b time.Duration) bool { return b > cut })
	return segments, boundaries
}

func sortedUnique(ts []time.Duration) []time.Duration {
	if len(ts) == 0 {
		return nil
	}
	slices.Sort(ts)
	return slices.Compact(ts)
}
