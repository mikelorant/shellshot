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
	"math"
	"slices"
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
}

// Build plans found, the spans of one recording in begin order.
//
// A scene becomes a segment carrying its speed, idle and hold hints (speed
// hints are milli-x). A hidden span becomes a Skip segment; it carries no
// hints. A span that would change nothing (a scene without usable hints, a
// hidden span under ShowHidden, an empty span) contributes neither a segment
// nor boundaries. Nested spans are flattened with timeline.FlattenSegments.
//
// When o.Tail is set and no visible event occurs after the last hidden span
// ends, that Skip segment is extended just past o.Tail.LastEvent (carrying any
// Hold from segments after it) and boundaries strictly after its Start are
// dropped. This prevents a forced end boundary, grid rounding, or a trailing
// non-visible event (such as EXIT) from leaking the post-hidden screen as the
// final frame.
func Build(found []spans.Span, o Options) (Plan, error) {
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
		seg := timeline.Segment{From: s.Start, To: s.End}
		switch s.Type {
		case event.SpanHidden:
			if o.ShowHidden {
				continue
			}
			seg.Skip = true
			hasHidden = true
			lastHiddenEnd = max(lastHiddenEnd, s.End)
		case event.SpanScene:
			if o.IgnoreHints {
				continue
			}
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
				continue
			}
		default:
			continue
		}
		ranges = append(ranges, seg)
		boundaries = append(boundaries, s.Start, s.End)
	}
	segments, err := timeline.FlattenSegments(ranges)
	if err != nil {
		return Plan{}, err
	}
	boundaries = sortedUnique(boundaries)
	if o.Tail != nil && hasHidden {
		segments, boundaries = trimTrailingHidden(segments, boundaries, lastHiddenEnd, *o.Tail)
	}
	return Plan{Segments: segments, Boundaries: boundaries}, nil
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
