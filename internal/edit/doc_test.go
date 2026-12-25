package edit

import (
	"errors"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mikelorant/shellshot/internal/export/spanplan"
	"github.com/mikelorant/shellshot/internal/recording/bin"
	"github.com/mikelorant/shellshot/internal/recording/bin/event"
	"github.com/mikelorant/shellshot/internal/recording/spans"
)

type sliceSource struct {
	events []bin.Event
	idx    int
}

func (s *sliceSource) Next() (bin.Event, error) {
	if s.idx >= len(s.events) {
		return bin.Event{}, io.EOF
	}
	ev := s.events[s.idx]
	s.idx++
	return ev, nil
}

// assertValidUnderScan encodes d.Spans as KindSpan events (End before Begin on
// equal timestamps, nested hidden closed before parent scene) and verifies
// spans.Scan reconstructs the exact span list without dropping any span.
func assertValidUnderScan(t *testing.T, d *Doc) {
	t.Helper()
	type spanEv struct {
		at    time.Duration
		isEnd bool
		depth int // hidden=1 closes before scene=0; scene=0 opens before hidden=1
		span  event.Span
	}
	var list []spanEv
	for _, s := range d.Spans {
		depth := 0
		if s.Parent != 0 {
			depth = 1
		}
		list = append(list,
			spanEv{
				at: s.Start, isEnd: false, depth: depth,
				span: event.Span{
					Op: event.SpanBegin, ID: s.ID, Type: s.Type,
					Parent: s.Parent, Name: s.Name, Hints: s.Hints,
				},
			},
			spanEv{
				at: s.End, isEnd: true, depth: depth,
				span: event.Span{Op: event.SpanEnd, ID: s.ID},
			},
		)
	}
	slices.SortStableFunc(list, func(a, b spanEv) int {
		if a.at != b.at {
			if a.at < b.at {
				return -1
			}
			return 1
		}
		if a.isEnd != b.isEnd {
			if a.isEnd {
				return -1
			}
			return 1
		}
		if a.isEnd && a.depth != b.depth {
			return b.depth - a.depth // close nested hidden before scene
		}
		if !a.isEnd && a.depth != b.depth {
			return a.depth - b.depth // open scene before nested hidden
		}
		return 0
	})
	src := &sliceSource{}
	for _, item := range list {
		src.events = append(src.events, bin.Event{
			At:   item.at,
			Kind: event.KindSpan,
			Data: event.AppendSpan(nil, item.span),
		})
	}
	got, err := spans.Scan(src)
	if err != nil {
		t.Fatalf("spans.Scan failed: %v", err)
	}
	if len(got) != len(d.Spans) {
		t.Fatalf("spans.Scan returned %d spans, want %d\ngot:  %+v\nwant: %+v", len(got), len(d.Spans), got, d.Spans)
	}
	for i, w := range d.Spans {
		g := got[i]
		if g.ID != w.ID || g.Type != w.Type || g.Name != w.Name || g.Parent != w.Parent ||
			g.Hints != w.Hints || g.Start != w.Start || g.End != w.End || g.Open {
			t.Errorf("span[%d] mismatch:\ngot:  %+v\nwant: %+v", i, g, w)
		}
	}
}

func TestTrimBoundsClampingAndClearing(t *testing.T) {
	t.Parallel()
	const dur = 10 * time.Second
	cases := []struct {
		name      string
		initial   Trim
		op        func(*Doc)
		wantTrim  Trim
		wantKept  time.Duration
		wantSpans int
	}{
		{
			name:     "set in within bounds",
			op:       func(d *Doc) { d.SetTrimIn(2 * time.Second) },
			wantTrim: Trim{In: 2 * time.Second},
			wantKept: 8 * time.Second,
		},
		{
			name:     "set in negative clamps to 0",
			initial:  Trim{In: 3 * time.Second},
			op:       func(d *Doc) { d.SetTrimIn(-5 * time.Second) },
			wantTrim: Trim{},
			wantKept: 10 * time.Second,
		},
		{
			name:     "set in past duration clamps below duration",
			op:       func(d *Doc) { d.SetTrimIn(20 * time.Second) },
			wantTrim: Trim{In: 10*time.Second - time.Nanosecond},
			wantKept: time.Nanosecond,
		},
		{
			name:     "set in past trim out clamps below trim out",
			initial:  Trim{Out: 7 * time.Second},
			op:       func(d *Doc) { d.SetTrimIn(9 * time.Second) },
			wantTrim: Trim{In: 7*time.Second - time.Nanosecond, Out: 7 * time.Second},
			wantKept: time.Nanosecond,
		},
		{
			name:     "set out within bounds",
			op:       func(d *Doc) { d.SetTrimOut(6 * time.Second) },
			wantTrim: Trim{Out: 6 * time.Second},
			wantKept: 6 * time.Second,
		},
		{
			name:     "set out at or past duration clears out",
			initial:  Trim{In: 2 * time.Second, Out: 6 * time.Second},
			op:       func(d *Doc) { d.SetTrimOut(12 * time.Second) },
			wantTrim: Trim{In: 2 * time.Second, Out: 0},
			wantKept: 8 * time.Second,
		},
		{
			name:     "set out at exact duration clears out",
			initial:  Trim{Out: 6 * time.Second},
			op:       func(d *Doc) { d.SetTrimOut(10 * time.Second) },
			wantTrim: Trim{},
			wantKept: 10 * time.Second,
		},
		{
			name:     "set out below trim in clamps above trim in",
			initial:  Trim{In: 4 * time.Second},
			op:       func(d *Doc) { d.SetTrimOut(2 * time.Second) },
			wantTrim: Trim{In: 4 * time.Second, Out: 4*time.Second + time.Nanosecond},
			wantKept: time.Nanosecond,
		},
		{
			name:     "set out at exact trim in clamps above trim in",
			initial:  Trim{In: 4 * time.Second},
			op:       func(d *Doc) { d.SetTrimOut(4 * time.Second) },
			wantTrim: Trim{In: 4 * time.Second, Out: 4*time.Second + time.Nanosecond},
			wantKept: time.Nanosecond,
		},
		{
			name:     "set out to zero when trim in is zero clears out",
			initial:  Trim{Out: 6 * time.Second},
			op:       func(d *Doc) { d.SetTrimOut(0) },
			wantTrim: Trim{},
			wantKept: 10 * time.Second,
		},
		{
			name:      "clear trim leaves user hidden span untouched",
			initial:   Trim{In: 1 * time.Second, Out: 9 * time.Second},
			op:        func(d *Doc) { d.ClearTrim() },
			wantTrim:  Trim{},
			wantKept:  8 * time.Second,
			wantSpans: 1,
		},
		{
			name:      "trim never mutates user hidden spans",
			op:        func(d *Doc) { d.SetTrimIn(3 * time.Second); d.SetTrimOut(8 * time.Second) },
			wantTrim:  Trim{In: 3 * time.Second, Out: 8 * time.Second},
			wantKept:  3 * time.Second, // [3,4] + [6,8] kept around hidden [4,6]
			wantSpans: 1,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var initialSpans []spans.Span
			if tc.wantSpans == 1 {
				initialSpans = []spans.Span{{
					ID: 1, Type: event.SpanHidden, Name: "redact",
					Start: 4 * time.Second, End: 6 * time.Second,
				}}
			}
			d := NewDoc(dur, nil, tc.initial, initialSpans)
			tc.op(d)
			if d.Trim != tc.wantTrim {
				t.Errorf("Trim = %+v, want %+v", d.Trim, tc.wantTrim)
			}
			if len(d.Spans) != tc.wantSpans {
				t.Fatalf("len(Spans) = %d, want %d: %+v", len(d.Spans), tc.wantSpans, d.Spans)
			}
			if tc.wantSpans == 1 {
				s := d.Spans[0]
				if s.Name != "redact" || s.Start != 4*time.Second || s.End != 6*time.Second {
					t.Errorf("user hidden span mutated: %+v", s)
				}
			}
			if got := d.KeptDuration(); got != tc.wantKept {
				t.Errorf("KeptDuration() = %v, want %v", got, tc.wantKept)
			}
			assertValidUnderScan(t, d)
		})
	}
}

func TestTrimZeroDurationDoc(t *testing.T) {
	t.Parallel()
	d := NewDoc(0, nil, Trim{In: time.Second, Out: 2 * time.Second}, nil)
	if !d.Trim.IsZero() {
		t.Fatalf("expected zero trim, got %+v", d.Trim)
	}
	d.SetTrimIn(time.Second)
	d.SetTrimOut(2 * time.Second)
	if !d.Trim.IsZero() || d.KeptDuration() != 0 {
		t.Fatalf("zero duration doc trim=%+v kept=%v", d.Trim, d.KeptDuration())
	}
}

func TestHideRangeMergeAndSceneBoundaries(t *testing.T) {
	t.Parallel()
	const dur = 12 * time.Second
	hints := event.SpanHints{Speed: 2000, Idle: time.Second, Hold: 500 * time.Millisecond}
	baseScenes := []spans.Span{
		{ID: 1, Type: event.SpanScene, Name: "setup", Hints: hints, Start: 0, End: 5 * time.Second},
		{ID: 2, Type: event.SpanScene, Name: "run", Start: 6 * time.Second, End: 10 * time.Second},
	}

	cases := []struct {
		name      string
		initial   []spans.Span
		hide      [][2]time.Duration
		wantErr   error
		wantSpans []SpanItem
	}{
		{
			name:    "empty range returns error",
			hide:    [][2]time.Duration{{3 * time.Second, 3 * time.Second}},
			wantErr: ErrEmptyRange,
		},
		{
			name:    "out of bounds empty after clamp returns error",
			hide:    [][2]time.Duration{{15 * time.Second, 20 * time.Second}},
			wantErr: ErrEmptyRange,
		},
		{
			name:    "reversed range is swapped and clamped",
			initial: nil,
			hide:    [][2]time.Duration{{4 * time.Second, 2 * time.Second}},
			wantSpans: []SpanItem{
				{ID: 1, Type: event.SpanHidden, Start: 2 * time.Second, End: 4 * time.Second},
			},
		},
		{
			name: "overlapping and touching hidden spans merge preserving name and hints",
			initial: []spans.Span{
				{ID: 1, Type: event.SpanHidden, Name: "secret", Hints: hints, Start: 1 * time.Second, End: 3 * time.Second},
				{ID: 2, Type: event.SpanHidden, Name: "other", Start: 5 * time.Second, End: 7 * time.Second},
			},
			hide: [][2]time.Duration{{3 * time.Second, 5 * time.Second}},
			wantSpans: []SpanItem{
				{ID: 1, Type: event.SpanHidden, Name: "secret", Hints: hints, Start: 1 * time.Second, End: 7 * time.Second},
			},
		},
		{
			name:    "hide crossing two scenes and gap splits at scene boundaries",
			initial: baseScenes,
			hide:    [][2]time.Duration{{3 * time.Second, 8 * time.Second}},
			wantSpans: []SpanItem{
				{ID: 1, Type: event.SpanScene, Name: "setup", Hints: hints, Start: 0, End: 5 * time.Second},
				{ID: 2, Type: event.SpanHidden, Parent: 1, Start: 3 * time.Second, End: 5 * time.Second},
				{ID: 3, Type: event.SpanHidden, Parent: 0, Start: 5 * time.Second, End: 6 * time.Second},
				{ID: 4, Type: event.SpanScene, Name: "run", Start: 6 * time.Second, End: 10 * time.Second},
				{ID: 5, Type: event.SpanHidden, Parent: 4, Start: 6 * time.Second, End: 8 * time.Second},
			},
		},
		{
			name: "hide merges across existing hidden spans inside adjacent scenes",
			initial: append(slices.Clone(baseScenes),
				spans.Span{ID: 3, Type: event.SpanHidden, Parent: 1, Name: "pw", Start: 2 * time.Second, End: 4 * time.Second},
				spans.Span{ID: 4, Type: event.SpanHidden, Parent: 2, Start: 7 * time.Second, End: 9 * time.Second},
			),
			hide: [][2]time.Duration{{4 * time.Second, 7 * time.Second}},
			wantSpans: []SpanItem{
				{ID: 1, Type: event.SpanScene, Name: "setup", Hints: hints, Start: 0, End: 5 * time.Second},
				{ID: 2, Type: event.SpanHidden, Parent: 1, Name: "pw", Start: 2 * time.Second, End: 5 * time.Second},
				{ID: 3, Type: event.SpanHidden, Parent: 0, Name: "pw", Start: 5 * time.Second, End: 6 * time.Second},
				{ID: 4, Type: event.SpanScene, Name: "run", Start: 6 * time.Second, End: 10 * time.Second},
				{ID: 5, Type: event.SpanHidden, Parent: 4, Name: "pw", Start: 6 * time.Second, End: 9 * time.Second},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			d := NewDoc(dur, nil, Trim{}, tc.initial)
			var err error
			for _, r := range tc.hide {
				err = d.HideRange(r[0], r[1])
			}
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("HideRange err = %v, want %v", err, tc.wantErr)
			}
			if tc.wantErr != nil {
				return
			}
			if !slices.Equal(d.Spans, tc.wantSpans) {
				t.Fatalf("Spans mismatch:\ngot:  %+v\nwant: %+v", d.Spans, tc.wantSpans)
			}
			assertValidUnderScan(t, d)
		})
	}
}

func TestUnhide(t *testing.T) {
	t.Parallel()
	const dur = 10 * time.Second
	hints := event.SpanHints{Speed: 4000}

	cases := []struct {
		name       string
		initial    []spans.Span
		start, end time.Duration
		wantErr    error
		wantSpans  []SpanItem
	}{
		{
			name:    "empty range errors",
			start:   2 * time.Second,
			end:     2 * time.Second,
			wantErr: ErrEmptyRange,
		},
		{
			name: "remove exact hidden span leaving scene intact",
			initial: []spans.Span{
				{ID: 1, Type: event.SpanScene, Name: "s1", Hints: hints, Start: 0, End: 8 * time.Second},
				{ID: 2, Type: event.SpanHidden, Parent: 1, Name: "h1", Start: 2 * time.Second, End: 5 * time.Second},
			},
			start: 2 * time.Second,
			end:   5 * time.Second,
			wantSpans: []SpanItem{
				{ID: 1, Type: event.SpanScene, Name: "s1", Hints: hints, Start: 0, End: 8 * time.Second},
			},
		},
		{
			name: "unhide interior splits hidden span into two keeping name and parent",
			initial: []spans.Span{
				{ID: 1, Type: event.SpanScene, Name: "s1", Start: 0, End: 10 * time.Second},
				{ID: 2, Type: event.SpanHidden, Parent: 1, Name: "redact", Start: 2 * time.Second, End: 8 * time.Second},
			},
			start: 4 * time.Second,
			end:   6 * time.Second,
			wantSpans: []SpanItem{
				{ID: 1, Type: event.SpanScene, Name: "s1", Start: 0, End: 10 * time.Second},
				{ID: 2, Type: event.SpanHidden, Parent: 1, Name: "redact", Start: 2 * time.Second, End: 4 * time.Second},
				{ID: 3, Type: event.SpanHidden, Parent: 1, Name: "redact", Start: 6 * time.Second, End: 8 * time.Second},
			},
		},
		{
			name: "unhide trims left and right edges across multiple hidden spans",
			initial: []spans.Span{
				{ID: 1, Type: event.SpanHidden, Name: "a", Start: 1 * time.Second, End: 4 * time.Second},
				{ID: 2, Type: event.SpanHidden, Name: "b", Start: 5 * time.Second, End: 9 * time.Second},
			},
			start: 3 * time.Second,
			end:   7 * time.Second,
			wantSpans: []SpanItem{
				{ID: 1, Type: event.SpanHidden, Name: "a", Start: 1 * time.Second, End: 3 * time.Second},
				{ID: 2, Type: event.SpanHidden, Name: "b", Start: 7 * time.Second, End: 9 * time.Second},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			d := NewDoc(dur, nil, Trim{}, tc.initial)
			err := d.Unhide(tc.start, tc.end)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("Unhide err = %v, want %v", err, tc.wantErr)
			}
			if tc.wantErr != nil {
				return
			}
			if !slices.Equal(d.Spans, tc.wantSpans) {
				t.Fatalf("Spans mismatch:\ngot:  %+v\nwant: %+v", d.Spans, tc.wantSpans)
			}
			assertValidUnderScan(t, d)
		})
	}
}

func TestSplitAt(t *testing.T) {
	t.Parallel()
	const dur = 10 * time.Second
	hints := event.SpanHints{Speed: 3000, Idle: 2 * time.Second, Hold: time.Second}

	cases := []struct {
		name      string
		initial   []spans.Span
		at        time.Duration
		wantErr   error
		wantSpans []SpanItem
	}{
		{
			name:    "outside any span returns ErrCannotSplit",
			at:      5 * time.Second,
			wantErr: ErrCannotSplit,
		},
		{
			name: "at exact boundary returns ErrCannotSplit",
			initial: []spans.Span{
				{ID: 1, Type: event.SpanScene, Name: "s", Start: 2 * time.Second, End: 6 * time.Second},
			},
			at:      2 * time.Second,
			wantErr: ErrCannotSplit,
		},
		{
			name: "split scene preserves hints and reparents nested hidden spans",
			initial: []spans.Span{
				{ID: 1, Type: event.SpanScene, Name: "demo", Hints: hints, Start: 0, End: 10 * time.Second},
				{ID: 2, Type: event.SpanHidden, Parent: 1, Name: "h1", Start: 1 * time.Second, End: 3 * time.Second},
				{ID: 3, Type: event.SpanHidden, Parent: 1, Name: "h2", Start: 6 * time.Second, End: 8 * time.Second},
			},
			at: 5 * time.Second,
			wantSpans: []SpanItem{
				{ID: 1, Type: event.SpanScene, Name: "demo", Hints: hints, Start: 0, End: 5 * time.Second},
				{ID: 2, Type: event.SpanHidden, Parent: 1, Name: "h1", Start: 1 * time.Second, End: 3 * time.Second},
				{ID: 3, Type: event.SpanScene, Name: "demo", Hints: hints, Start: 5 * time.Second, End: 10 * time.Second},
				{ID: 4, Type: event.SpanHidden, Parent: 3, Name: "h2", Start: 6 * time.Second, End: 8 * time.Second},
			},
		},
		{
			name: "split inside nested hidden splits hidden only and preserves touching halves",
			initial: []spans.Span{
				{ID: 1, Type: event.SpanScene, Name: "demo", Hints: hints, Start: 0, End: 10 * time.Second},
				{ID: 2, Type: event.SpanHidden, Parent: 1, Name: "h", Start: 2 * time.Second, End: 8 * time.Second},
			},
			at: 5 * time.Second,
			wantSpans: []SpanItem{
				{ID: 1, Type: event.SpanScene, Name: "demo", Hints: hints, Start: 0, End: 10 * time.Second},
				{ID: 2, Type: event.SpanHidden, Parent: 1, Name: "h", Start: 2 * time.Second, End: 5 * time.Second},
				{ID: 3, Type: event.SpanHidden, Parent: 1, Name: "h", Start: 5 * time.Second, End: 8 * time.Second},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			d := NewDoc(dur, nil, Trim{}, tc.initial)
			err := d.SplitAt(tc.at)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("SplitAt err = %v, want %v", err, tc.wantErr)
			}
			if tc.wantErr != nil {
				return
			}
			if !slices.Equal(d.Spans, tc.wantSpans) {
				t.Fatalf("Spans mismatch:\ngot:  %+v\nwant: %+v", d.Spans, tc.wantSpans)
			}
			assertValidUnderScan(t, d)
		})
	}
}

func TestRename(t *testing.T) {
	t.Parallel()
	hints := event.SpanHints{Speed: 2000}
	d := NewDoc(10*time.Second, nil, Trim{}, []spans.Span{
		{ID: 1, Type: event.SpanScene, Name: "old", Hints: hints, Start: 0, End: 5 * time.Second},
	})

	if err := d.Rename(1, "new name ✓"); err != nil {
		t.Fatalf("Rename: %v", err)
	}
	if d.Spans[0].Name != "new name ✓" || d.Spans[0].Hints != hints {
		t.Fatalf("after Rename: %+v", d.Spans[0])
	}
	if err := d.Rename(99, "nope"); !errors.Is(err, ErrSpanNotFound) {
		t.Errorf("missing id err = %v, want ErrSpanNotFound", err)
	}
	if err := d.Rename(1, strings.Repeat("x", event.MaxSpanName+1)); !errors.Is(err, ErrInvalidName) {
		t.Errorf("too long err = %v, want ErrInvalidName", err)
	}
	if err := d.Rename(1, string([]byte{0xff, 0xfe})); !errors.Is(err, ErrInvalidName) {
		t.Errorf("invalid utf8 err = %v, want ErrInvalidName", err)
	}
}

func TestKeptDurationCombinedTrimAndHidden(t *testing.T) {
	t.Parallel()
	const dur = 10 * time.Second
	cases := []struct {
		name  string
		trim  Trim
		tail  *spanplan.Tail
		spans []spans.Span
		want  time.Duration
	}{
		{
			name: "no trim no hidden",
			want: 10 * time.Second,
		},
		{
			name: "disjoint trim and hidden",
			trim: Trim{In: 2 * time.Second, Out: 8 * time.Second},
			spans: []spans.Span{
				{ID: 1, Type: event.SpanHidden, Start: 3 * time.Second, End: 5 * time.Second},
			},
			want: 4 * time.Second,
		},
		{
			name: "hidden overlapping trim in does not double subtract",
			trim: Trim{In: 2 * time.Second, Out: 8 * time.Second},
			spans: []spans.Span{
				{ID: 1, Type: event.SpanHidden, Start: 1 * time.Second, End: 3 * time.Second},
			},
			want: 5 * time.Second,
		},
		{
			name: "hidden overlapping trim out with tail set clamps to duration",
			trim: Trim{Out: 8 * time.Second},
			tail: &spanplan.Tail{HasVisible: true, LastVisible: 6 * time.Second, LastEvent: 10 * time.Second},
			spans: []spans.Span{
				{ID: 1, Type: event.SpanHidden, Start: 7 * time.Second, End: 9 * time.Second},
			},
			want: 7 * time.Second,
		},
		{
			name: "entire recording covered by trim",
			trim: Trim{In: 5 * time.Second, Out: 5 * time.Second},
			spans: []spans.Span{
				{ID: 1, Type: event.SpanHidden, Start: 2 * time.Second, End: 4 * time.Second},
			},
			want: 0,
		},
		{
			name: "hidden spans cover kept middle completely",
			trim: Trim{In: 2 * time.Second, Out: 8 * time.Second},
			spans: []spans.Span{
				{ID: 1, Type: event.SpanHidden, Start: 2 * time.Second, End: 5 * time.Second},
				{ID: 2, Type: event.SpanHidden, Start: 5 * time.Second, End: 8 * time.Second},
			},
			want: 0,
		},
		{
			name: "scenes without hidden do not change kept duration",
			trim: Trim{In: 1 * time.Second},
			spans: []spans.Span{
				{ID: 1, Type: event.SpanScene, Name: "fast", Hints: event.SpanHints{Speed: 4000}, Start: 2 * time.Second, End: 6 * time.Second},
			},
			want: 9 * time.Second,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			d := NewDoc(dur, tc.tail, tc.trim, tc.spans)
			before := d.Snapshot()
			if got := d.KeptDuration(); got != tc.want {
				t.Errorf("KeptDuration() = %v, want %v", got, tc.want)
			}
			if !before.Equal(d.Snapshot()) {
				t.Errorf("KeptDuration mutated Doc state")
			}
		})
	}
}

func TestAddScene(t *testing.T) {
	t.Parallel()

	t.Run("valid non-overlapping enclosing hidden and undo/redo", func(t *testing.T) {
		t.Parallel()
		d := NewDoc(12*time.Second, nil, Trim{}, []spans.Span{
			{ID: 1, Type: event.SpanScene, Name: "intro", Start: 0, End: 3 * time.Second},
			{ID: 2, Type: event.SpanHidden, Name: "secret", Start: 5 * time.Second, End: 7 * time.Second},
			{ID: 3, Type: event.SpanScene, Name: "outro", Start: 9 * time.Second, End: 12 * time.Second},
		})
		h := NewHistory(16)
		before := d.Snapshot()

		// Adjacent boundary [3s, 9s] touches intro end and outro start without overlap.
		got, err := d.AddScene(3*time.Second, 9*time.Second, "  demo  ")
		if err != nil {
			t.Fatalf("AddScene: %v", err)
		}
		if got.Type != event.SpanScene || got.Name != "demo" || got.Start != 3*time.Second || got.End != 9*time.Second || got.ID == 0 {
			t.Fatalf("AddScene returned unexpected span: %+v", got)
		}
		if d.Rev != 0 || d.Dirty() {
			t.Fatalf("expected Rev=0 and Dirty()=false after AddScene before Commit, got Rev=%d Dirty=%v", d.Rev, d.Dirty())
		}

		// Verify all span IDs are unique and positive, and the enclosed hidden span is linked.
		seenIDs := make(map[uint64]bool, len(d.Spans))
		var hidden SpanItem
		for _, s := range d.Spans {
			if s.ID == 0 || seenIDs[s.ID] {
				t.Fatalf("invalid or duplicate span ID in %+v", d.Spans)
			}
			seenIDs[s.ID] = true
			if s.Type == event.SpanHidden {
				hidden = s
			}
		}
		if hidden.Parent != got.ID {
			t.Fatalf("expected hidden span parent=%d, got %+v", got.ID, hidden)
		}

		// Undo/redo snapshot round-trip.
		if !h.Commit(d, "add scene", before) {
			t.Fatal("expected History.Commit to record AddScene")
		}
		if d.Rev != 1 || !d.Dirty() {
			t.Fatalf("expected Rev=1 and Dirty()=true after Commit, got Rev=%d Dirty=%v", d.Rev, d.Dirty())
		}
		after := d.Snapshot()
		if _, ok := h.Undo(d); !ok {
			t.Fatal("expected Undo to succeed")
		}
		if !d.Snapshot().Equal(before) {
			t.Fatalf("after Undo got %+v, want %+v", d.Snapshot(), before)
		}
		if d.Rev != 0 || d.Dirty() {
			t.Fatalf("expected Rev=0 and Dirty()=false after Undo, got Rev=%d Dirty=%v", d.Rev, d.Dirty())
		}
		if _, ok := h.Redo(d); !ok {
			t.Fatal("expected Redo to succeed")
		}
		if !d.Snapshot().Equal(after) {
			t.Fatalf("after Redo got %+v, want %+v", d.Snapshot(), after)
		}
		if d.Rev != 1 || !d.Dirty() {
			t.Fatalf("expected Rev=1 and Dirty()=true after Redo, got Rev=%d Dirty=%v", d.Rev, d.Dirty())
		}
	})

	t.Run("clamps end past duration", func(t *testing.T) {
		t.Parallel()
		d := NewDoc(10*time.Second, nil, Trim{}, nil)
		got, err := d.AddScene(6*time.Second, 20*time.Second, "tail")
		if err != nil {
			t.Fatalf("AddScene: %v", err)
		}
		if got.Start != 6*time.Second || got.End != 10*time.Second {
			t.Fatalf("got [%v, %v], want [6s, 10s]", got.Start, got.End)
		}
	})

	t.Run("validation errors", func(t *testing.T) {
		t.Parallel()
		d := NewDoc(10*time.Second, nil, Trim{}, []spans.Span{
			{ID: 1, Type: event.SpanScene, Name: "existing", Start: 2 * time.Second, End: 6 * time.Second},
		})
		cases := []struct {
			name    string
			start   time.Duration
			end     time.Duration
			scName  string
			wantErr error
		}{
			{"negative start", -time.Second, time.Second, "a", ErrEmptyRange},
			{"equal bounds", time.Second, time.Second, "a", ErrEmptyRange},
			{"reversed bounds", 5 * time.Second, 2 * time.Second, "a", ErrEmptyRange},
			{"beyond duration", 12 * time.Second, 15 * time.Second, "a", ErrEmptyRange},
			{"empty name", 6 * time.Second, 8 * time.Second, "", ErrInvalidName},
			{"whitespace name", 6 * time.Second, 8 * time.Second, "   \t ", ErrInvalidName},
			{"too long name", 6 * time.Second, 8 * time.Second, strings.Repeat("n", event.MaxSpanName+1), ErrInvalidName},
			{"invalid utf8", 6 * time.Second, 8 * time.Second, string([]byte{0xff, 0xfe}), ErrInvalidName},
			{"overlap partial left", 1 * time.Second, 3 * time.Second, "a", ErrSceneOverlap},
			{"overlap partial right", 5 * time.Second, 7 * time.Second, "a", ErrSceneOverlap},
			{"overlap inside", 3 * time.Second, 5 * time.Second, "a", ErrSceneOverlap},
			{"overlap enclosing", 1 * time.Second, 8 * time.Second, "a", ErrSceneOverlap},
			{"duplicate name", 6 * time.Second, 8 * time.Second, "existing", ErrSceneDuplicate},
			{"duplicate name trimmed", 6 * time.Second, 8 * time.Second, "  existing  ", ErrSceneDuplicate},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				dd := NewDoc(d.Duration, nil, d.Trim, []spans.Span{
					{ID: 1, Type: event.SpanScene, Name: "existing", Start: 2 * time.Second, End: 6 * time.Second},
				})
				before := dd.Snapshot()
				beforeRev := dd.Rev
				if _, err := dd.AddScene(tc.start, tc.end, tc.scName); !errors.Is(err, tc.wantErr) {
					t.Errorf("AddScene(%v, %v, %q) err = %v, want %v", tc.start, tc.end, tc.scName, err, tc.wantErr)
				}
				if !dd.Snapshot().Equal(before) || dd.Rev != beforeRev {
					t.Errorf("failed AddScene mutated Doc state")
				}
			})
		}
	})
}

func TestDeleteScene(t *testing.T) {
	t.Parallel()

	t.Run("removes scene, preserves nested hidden with parent 0, and undo/redo", func(t *testing.T) {
		t.Parallel()
		d := NewDoc(12*time.Second, nil, Trim{}, []spans.Span{
			{ID: 1, Type: event.SpanScene, Name: "intro", Start: 0, End: 8 * time.Second},
			{ID: 2, Type: event.SpanHidden, Name: "secret", Start: 2 * time.Second, End: 4 * time.Second},
			{ID: 3, Type: event.SpanScene, Name: "outro", Start: 8 * time.Second, End: 12 * time.Second},
		})
		if len(d.Spans) != 3 || d.Spans[1].Type != event.SpanHidden || d.Spans[1].Parent != d.Spans[0].ID {
			t.Fatalf("unexpected initial spans: %+v", d.Spans)
		}
		h := NewHistory(16)
		before := d.Snapshot()

		if err := d.DeleteScene(d.Spans[0].ID); err != nil {
			t.Fatalf("DeleteScene: %v", err)
		}
		if d.Rev != 0 || d.Dirty() {
			t.Fatalf("expected Rev=0 and Dirty()=false after DeleteScene before Commit, got Rev=%d Dirty=%v", d.Rev, d.Dirty())
		}
		if len(d.Spans) != 2 {
			t.Fatalf("expected 2 spans after DeleteScene, got %+v", d.Spans)
		}
		if d.Spans[0].Type != event.SpanHidden || d.Spans[0].Name != "secret" || d.Spans[0].Start != 2*time.Second || d.Spans[0].End != 4*time.Second || d.Spans[0].Parent != 0 {
			t.Fatalf("expected nested hidden span intact with Parent=0, got %+v", d.Spans[0])
		}
		if d.Spans[1].Type != event.SpanScene || d.Spans[1].Name != "outro" {
			t.Fatalf("expected outro scene preserved, got %+v", d.Spans[1])
		}

		if !h.Commit(d, "delete scene intro", before) {
			t.Fatal("expected History.Commit to record DeleteScene")
		}
		if d.Rev != 1 || !d.Dirty() {
			t.Fatalf("expected Rev=1 and Dirty()=true after Commit, got Rev=%d Dirty=%v", d.Rev, d.Dirty())
		}
		after := d.Snapshot()

		if _, ok := h.Undo(d); !ok {
			t.Fatal("expected Undo to succeed")
		}
		if !d.Snapshot().Equal(before) {
			t.Fatalf("after Undo got %+v, want %+v", d.Snapshot(), before)
		}
		if d.Rev != 0 || d.Dirty() {
			t.Fatalf("expected Rev=0 and Dirty()=false after Undo, got Rev=%d Dirty=%v", d.Rev, d.Dirty())
		}

		if _, ok := h.Redo(d); !ok {
			t.Fatal("expected Redo to succeed")
		}
		if !d.Snapshot().Equal(after) {
			t.Fatalf("after Redo got %+v, want %+v", d.Snapshot(), after)
		}
		if d.Rev != 1 || !d.Dirty() {
			t.Fatalf("expected Rev=1 and Dirty()=true after Redo, got Rev=%d Dirty=%v", d.Rev, d.Dirty())
		}
	})

	t.Run("missing id returns ErrSpanNotFound without mutation", func(t *testing.T) {
		t.Parallel()
		d := NewDoc(10*time.Second, nil, Trim{}, []spans.Span{
			{ID: 1, Type: event.SpanScene, Name: "intro", Start: 0, End: 5 * time.Second},
		})
		before := d.Snapshot()
		if err := d.DeleteScene(99); !errors.Is(err, ErrSpanNotFound) {
			t.Fatalf("DeleteScene(99) err = %v, want %v", err, ErrSpanNotFound)
		}
		if !d.Snapshot().Equal(before) || d.Rev != 0 {
			t.Fatalf("failed DeleteScene mutated doc: %+v rev=%d", d.Snapshot(), d.Rev)
		}
	})

	t.Run("rejects SpanHidden without mutation", func(t *testing.T) {
		t.Parallel()
		d := NewDoc(10*time.Second, nil, Trim{}, []spans.Span{
			{ID: 1, Type: event.SpanScene, Name: "intro", Start: 0, End: 5 * time.Second},
			{ID: 2, Type: event.SpanHidden, Name: "secret", Start: 1 * time.Second, End: 2 * time.Second},
		})
		before := d.Snapshot()
		if err := d.DeleteScene(d.Spans[1].ID); err == nil {
			t.Fatal("expected error when deleting SpanHidden")
		}
		if !d.Snapshot().Equal(before) || d.Rev != 0 {
			t.Fatalf("failed DeleteScene on SpanHidden mutated doc: %+v rev=%d", d.Snapshot(), d.Rev)
		}
	})
}

func TestNewDocMergesTouchingHiddenSpans(t *testing.T) {
	t.Parallel()
	const dur = 12 * time.Second
	hintsA := event.SpanHints{Speed: 2000, Idle: time.Second}
	hintsB := event.SpanHints{Speed: 4000, Hold: 500 * time.Millisecond}

	cases := []struct {
		name      string
		initial   []spans.Span
		wantSpans []SpanItem
	}{
		{
			name: "touching top-level hidden spans merge keeping earlier name and hints",
			initial: []spans.Span{
				{ID: 5, Type: event.SpanHidden, Name: "first", Hints: hintsA, Start: 7694000 * time.Microsecond, End: 7881600 * time.Microsecond},
				{ID: 6, Type: event.SpanHidden, Name: "second", Hints: hintsB, Start: 7881600 * time.Microsecond, End: 8819900 * time.Microsecond},
			},
			wantSpans: []SpanItem{
				{ID: 1, Type: event.SpanHidden, Name: "first", Hints: hintsA, Start: 7694000 * time.Microsecond, End: 8819900 * time.Microsecond},
			},
		},
		{
			name: "fills empty name and zero hints from later touching span",
			initial: []spans.Span{
				{ID: 1, Type: event.SpanHidden, Start: 1 * time.Second, End: 2 * time.Second},
				{ID: 2, Type: event.SpanHidden, Name: "later", Hints: hintsB, Start: 2 * time.Second, End: 4 * time.Second},
			},
			wantSpans: []SpanItem{
				{ID: 1, Type: event.SpanHidden, Name: "later", Hints: hintsB, Start: 1 * time.Second, End: 4 * time.Second},
			},
		},
		{
			name: "chain of three merges and following scene reparents with sequential IDs",
			initial: []spans.Span{
				{ID: 1, Type: event.SpanHidden, Name: "a", Start: 1 * time.Second, End: 2 * time.Second},
				{ID: 2, Type: event.SpanHidden, Hints: hintsA, Start: 2 * time.Second, End: 3 * time.Second},
				{ID: 3, Type: event.SpanHidden, Name: "c", Hints: hintsB, Start: 3 * time.Second, End: 4 * time.Second},
				{ID: 4, Type: event.SpanScene, Name: "demo", Start: 5 * time.Second, End: 10 * time.Second},
				{ID: 5, Type: event.SpanHidden, Parent: 4, Name: "inner", Start: 6 * time.Second, End: 8 * time.Second},
			},
			wantSpans: []SpanItem{
				{ID: 1, Type: event.SpanHidden, Name: "a", Hints: hintsA, Start: 1 * time.Second, End: 4 * time.Second},
				{ID: 2, Type: event.SpanScene, Name: "demo", Start: 5 * time.Second, End: 10 * time.Second},
				{ID: 3, Type: event.SpanHidden, Parent: 2, Name: "inner", Start: 6 * time.Second, End: 8 * time.Second},
			},
		},
		{
			name: "touching hidden spans inside same scene merge",
			initial: []spans.Span{
				{ID: 1, Type: event.SpanScene, Name: "demo", Start: 0, End: 10 * time.Second},
				{ID: 2, Type: event.SpanHidden, Parent: 1, Name: "h1", Start: 2 * time.Second, End: 4 * time.Second},
				{ID: 3, Type: event.SpanHidden, Parent: 1, Name: "h2", Start: 4 * time.Second, End: 6 * time.Second},
			},
			wantSpans: []SpanItem{
				{ID: 1, Type: event.SpanScene, Name: "demo", Start: 0, End: 10 * time.Second},
				{ID: 2, Type: event.SpanHidden, Parent: 1, Name: "h1", Start: 2 * time.Second, End: 6 * time.Second},
			},
		},
		{
			name: "does not merge across scene boundary when parent differs",
			initial: []spans.Span{
				{ID: 1, Type: event.SpanScene, Name: "s1", Start: 0, End: 5 * time.Second},
				{ID: 2, Type: event.SpanHidden, Parent: 1, Name: "in-s1", Start: 3 * time.Second, End: 5 * time.Second},
				{ID: 3, Type: event.SpanHidden, Parent: 0, Name: "outside", Start: 5 * time.Second, End: 7 * time.Second},
				{ID: 4, Type: event.SpanScene, Name: "s2", Start: 7 * time.Second, End: 10 * time.Second},
				{ID: 5, Type: event.SpanHidden, Parent: 4, Name: "in-s2", Start: 7 * time.Second, End: 9 * time.Second},
			},
			wantSpans: []SpanItem{
				{ID: 1, Type: event.SpanScene, Name: "s1", Start: 0, End: 5 * time.Second},
				{ID: 2, Type: event.SpanHidden, Parent: 1, Name: "in-s1", Start: 3 * time.Second, End: 5 * time.Second},
				{ID: 3, Type: event.SpanHidden, Parent: 0, Name: "outside", Start: 5 * time.Second, End: 7 * time.Second},
				{ID: 4, Type: event.SpanScene, Name: "s2", Start: 7 * time.Second, End: 10 * time.Second},
				{ID: 5, Type: event.SpanHidden, Parent: 4, Name: "in-s2", Start: 7 * time.Second, End: 9 * time.Second},
			},
		},
		{
			name: "does not merge across adjacent scene boundary",
			initial: []spans.Span{
				{ID: 1, Type: event.SpanScene, Name: "s1", Start: 0, End: 5 * time.Second},
				{ID: 2, Type: event.SpanHidden, Parent: 1, Name: "in-s1", Start: 3 * time.Second, End: 5 * time.Second},
				{ID: 3, Type: event.SpanScene, Name: "s2", Start: 5 * time.Second, End: 10 * time.Second},
				{ID: 4, Type: event.SpanHidden, Parent: 3, Name: "in-s2", Start: 5 * time.Second, End: 7 * time.Second},
			},
			wantSpans: []SpanItem{
				{ID: 1, Type: event.SpanScene, Name: "s1", Start: 0, End: 5 * time.Second},
				{ID: 2, Type: event.SpanHidden, Parent: 1, Name: "in-s1", Start: 3 * time.Second, End: 5 * time.Second},
				{ID: 3, Type: event.SpanScene, Name: "s2", Start: 5 * time.Second, End: 10 * time.Second},
				{ID: 4, Type: event.SpanHidden, Parent: 3, Name: "in-s2", Start: 5 * time.Second, End: 7 * time.Second},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			d := NewDoc(dur, nil, Trim{}, tc.initial)
			if !slices.Equal(d.Spans, tc.wantSpans) {
				t.Fatalf("Spans mismatch:\ngot:  %+v\nwant: %+v", d.Spans, tc.wantSpans)
			}
			for i, s := range d.Spans {
				if wantID := uint64(i + 1); s.ID != wantID {
					t.Errorf("Spans[%d].ID = %d, want %d", i, s.ID, wantID)
				}
			}
			assertValidUnderScan(t, d)
		})
	}
}
