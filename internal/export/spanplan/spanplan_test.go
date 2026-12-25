package spanplan

import (
	"math"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/mikelorant/shellshot/internal/export/timeline"
	"github.com/mikelorant/shellshot/internal/recording/bin/event"
	"github.com/mikelorant/shellshot/internal/recording/spans"
)

const sec = time.Second

func scene(id uint64, from, to time.Duration, h event.SpanHints) spans.Span {
	return spans.Span{ID: id, Type: event.SpanScene, Name: "s", Hints: h, Start: from, End: to}
}

func hidden(id, parent uint64, from, to time.Duration) spans.Span {
	s := spans.Span{ID: id, Type: event.SpanHidden, Parent: parent, Start: from, End: to}
	if parent != 0 {
		s.Depth = 1
	}
	return s
}

var allHints = event.SpanHints{Speed: 8000, Idle: 500 * time.Millisecond, Hold: sec}

func TestBuildNoSpansIsEmpty(t *testing.T) {
	t.Parallel()
	for _, in := range [][]spans.Span{nil, {}} {
		p, err := Build(in, Options{})
		if err != nil {
			t.Fatal(err)
		}
		if p.Segments != nil || p.Boundaries != nil {
			t.Errorf("Build(%v) = %+v, want the zero Plan", in, p)
		}
	}
}

func TestBuildSceneHints(t *testing.T) {
	t.Parallel()
	p, err := Build([]spans.Span{scene(1, 2*sec, 5*sec, allHints)}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	want := []timeline.Segment{{From: 2 * sec, To: 5 * sec, Speed: 8, IdleLimit: 500 * time.Millisecond, Hold: sec}}
	if !reflect.DeepEqual(p.Segments, want) {
		t.Errorf("Segments = %+v, want %+v", p.Segments, want)
	}
	if wantB := []time.Duration{2 * sec, 5 * sec}; !reflect.DeepEqual(p.Boundaries, wantB) {
		t.Errorf("Boundaries = %v, want %v", p.Boundaries, wantB)
	}
}

func TestBuildSpeedMilliX(t *testing.T) {
	t.Parallel()
	p, err := Build([]spans.Span{scene(1, 0, sec, event.SpanHints{Speed: 1500})}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Segments) != 1 || p.Segments[0].Speed != 1.5 {
		t.Errorf("Segments = %+v, want one segment with speed 1.5", p.Segments)
	}
}

func TestBuildHiddenIsSkipWithBoundaries(t *testing.T) {
	t.Parallel()
	p, err := Build([]spans.Span{hidden(1, 0, sec, 3*sec)}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	want := []timeline.Segment{{From: sec, To: 3 * sec, Skip: true}}
	if !reflect.DeepEqual(p.Segments, want) {
		t.Errorf("Segments = %+v, want %+v", p.Segments, want)
	}
	if wantB := []time.Duration{sec, 3 * sec}; !reflect.DeepEqual(p.Boundaries, wantB) {
		t.Errorf("Boundaries = %v, want %v", p.Boundaries, wantB)
	}
}

func TestBuildHiddenInsideSceneIsFlattened(t *testing.T) {
	t.Parallel()
	in := []spans.Span{
		scene(1, 0, 10*sec, event.SpanHints{Speed: 4000, Hold: sec}),
		hidden(2, 1, 3*sec, 5*sec),
	}
	p, err := Build(in, Options{})
	if err != nil {
		t.Fatal(err)
	}
	want := []timeline.Segment{
		{From: 0, To: 3 * sec, Speed: 4},
		{From: 3 * sec, To: 5 * sec, Speed: 4, Skip: true},
		{From: 5 * sec, To: 10 * sec, Speed: 4, Hold: sec},
	}
	if !reflect.DeepEqual(p.Segments, want) {
		t.Errorf("Segments = %+v, want %+v", p.Segments, want)
	}
	if wantB := []time.Duration{0, 3 * sec, 5 * sec, 10 * sec}; !reflect.DeepEqual(p.Boundaries, wantB) {
		t.Errorf("Boundaries = %v, want %v", p.Boundaries, wantB)
	}
}

// A hidden span that ends together with its scene (the scene's end closed
// it) shares the end boundary.
func TestBuildSharedBoundariesAreListedOnce(t *testing.T) {
	t.Parallel()
	in := []spans.Span{
		scene(1, sec, 4*sec, event.SpanHints{Speed: 2000}),
		hidden(2, 1, 2*sec, 4*sec),
	}
	p, err := Build(in, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if wantB := []time.Duration{sec, 2 * sec, 4 * sec}; !reflect.DeepEqual(p.Boundaries, wantB) {
		t.Errorf("Boundaries = %v, want %v", p.Boundaries, wantB)
	}
}

func TestBuildExplicitFlagsDropTheirHint(t *testing.T) {
	t.Parallel()
	in := []spans.Span{scene(1, 0, 4*sec, allHints)}
	tests := []struct {
		name string
		opts Options
		want timeline.Segment
	}{
		{"speed", Options{FlagSpeed: true}, timeline.Segment{To: 4 * sec, IdleLimit: 500 * time.Millisecond, Hold: sec}},
		{"idle", Options{FlagIdleLimit: true}, timeline.Segment{To: 4 * sec, Speed: 8, Hold: sec}},
		{"hold", Options{FlagHold: true}, timeline.Segment{To: 4 * sec, Speed: 8, IdleLimit: 500 * time.Millisecond}},
	}
	for _, tt := range tests {
		p, err := Build(in, tt.opts)
		if err != nil {
			t.Fatal(err)
		}
		if want := []timeline.Segment{tt.want}; !reflect.DeepEqual(p.Segments, want) {
			t.Errorf("%s: Segments = %+v, want %+v", tt.name, p.Segments, want)
		}
	}
}

// With every flag explicit a scene has nothing left to say, and neither the
// segment nor the forced frames are planned. A hidden span still is.
func TestBuildSceneWithNoEffectIsDropped(t *testing.T) {
	t.Parallel()
	in := []spans.Span{scene(1, 0, 4*sec, allHints), hidden(2, 1, sec, 2*sec)}
	p, err := Build(in, Options{FlagSpeed: true, FlagIdleLimit: true, FlagHold: true})
	if err != nil {
		t.Fatal(err)
	}
	want := []timeline.Segment{{From: sec, To: 2 * sec, Skip: true}}
	if !reflect.DeepEqual(p.Segments, want) {
		t.Errorf("Segments = %+v, want %+v", p.Segments, want)
	}
	if wantB := []time.Duration{sec, 2 * sec}; !reflect.DeepEqual(p.Boundaries, wantB) {
		t.Errorf("Boundaries = %v, want %v", p.Boundaries, wantB)
	}
}

func TestBuildNoHintsKeepsHidden(t *testing.T) {
	t.Parallel()
	in := []spans.Span{scene(1, 0, 6*sec, allHints), hidden(2, 1, 2*sec, 3*sec)}
	p, err := Build(in, Options{IgnoreHints: true})
	if err != nil {
		t.Fatal(err)
	}
	want := []timeline.Segment{{From: 2 * sec, To: 3 * sec, Skip: true}}
	if !reflect.DeepEqual(p.Segments, want) {
		t.Errorf("Segments = %+v, want %+v", p.Segments, want)
	}
}

func TestBuildShowHiddenKeepsHints(t *testing.T) {
	t.Parallel()
	in := []spans.Span{scene(1, 0, 6*sec, event.SpanHints{Speed: 2000}), hidden(2, 1, 2*sec, 3*sec)}
	p, err := Build(in, Options{ShowHidden: true})
	if err != nil {
		t.Fatal(err)
	}
	want := []timeline.Segment{{From: 0, To: 6 * sec, Speed: 2}}
	if !reflect.DeepEqual(p.Segments, want) {
		t.Errorf("Segments = %+v, want %+v", p.Segments, want)
	}
	if wantB := []time.Duration{0, 6 * sec}; !reflect.DeepEqual(p.Boundaries, wantB) {
		t.Errorf("Boundaries = %v, want %v", p.Boundaries, wantB)
	}
}

func TestBuildNoHintsAndShowHiddenPlanNothing(t *testing.T) {
	t.Parallel()
	in := []spans.Span{scene(1, 0, 6*sec, allHints), hidden(2, 1, 2*sec, 3*sec)}
	p, err := Build(in, Options{IgnoreHints: true, ShowHidden: true})
	if err != nil {
		t.Fatal(err)
	}
	if p.Segments != nil || p.Boundaries != nil {
		t.Errorf("plan = %+v, want the zero Plan", p)
	}
}

func TestBuildSkipsEmptySpansAndKeepsOpenOnes(t *testing.T) {
	t.Parallel()
	open := scene(2, 3*sec, 5*sec, event.SpanHints{Speed: 2000})
	open.Open = true
	in := []spans.Span{scene(1, sec, sec, allHints), open}
	p, err := Build(in, Options{})
	if err != nil {
		t.Fatal(err)
	}
	want := []timeline.Segment{{From: 3 * sec, To: 5 * sec, Speed: 2}}
	if !reflect.DeepEqual(p.Segments, want) {
		t.Errorf("Segments = %+v, want %+v", p.Segments, want)
	}
	if wantB := []time.Duration{3 * sec, 5 * sec}; !reflect.DeepEqual(p.Boundaries, wantB) {
		t.Errorf("Boundaries = %v, want %v", p.Boundaries, wantB)
	}
}

func TestBuildTwoScenesAndHiddenBetween(t *testing.T) {
	t.Parallel()
	in := []spans.Span{
		scene(1, 0, 2*sec, event.SpanHints{Speed: 2000}),
		hidden(2, 0, 2*sec, 3*sec),
		scene(3, 3*sec, 5*sec, event.SpanHints{Speed: 4000}),
	}
	p, err := Build(in, Options{})
	if err != nil {
		t.Fatal(err)
	}
	want := []timeline.Segment{
		{From: 0, To: 2 * sec, Speed: 2},
		{From: 2 * sec, To: 3 * sec, Skip: true},
		{From: 3 * sec, To: 5 * sec, Speed: 4},
	}
	if !reflect.DeepEqual(p.Segments, want) {
		t.Errorf("Segments = %+v, want %+v", p.Segments, want)
	}
	if wantB := []time.Duration{0, 2 * sec, 3 * sec, 5 * sec}; !reflect.DeepEqual(p.Boundaries, wantB) {
		t.Errorf("Boundaries = %v, want %v", p.Boundaries, wantB)
	}
}

func TestBuildSegmentsTable(t *testing.T) {
	t.Parallel()
	openHidden := hidden(1, 0, 4*sec, 6*sec)
	openHidden.Open = true
	hintScene := scene(1, 2*sec, 5*sec, allHints)
	tests := []struct {
		name  string
		found []spans.Span
		opts  Options
		want  []timeline.Segment
	}{
		{"no spans", nil, Options{}, nil},
		{"hidden at the start", []spans.Span{hidden(1, 0, 0, 2*sec)}, Options{},
			[]timeline.Segment{{From: 0, To: 2 * sec, Skip: true}}},
		{"hidden in the middle", []spans.Span{hidden(1, 0, 2*sec, 3*sec)}, Options{},
			[]timeline.Segment{{From: 2 * sec, To: 3 * sec, Skip: true}}},
		{"unclosed hidden runs to the end of the recording", []spans.Span{openHidden}, Options{},
			[]timeline.Segment{{From: 4 * sec, To: 6 * sec, Skip: true}}},
		{"scene hints", []spans.Span{hintScene}, Options{},
			[]timeline.Segment{{From: 2 * sec, To: 5 * sec, Speed: 8, IdleLimit: 500 * time.Millisecond, Hold: sec}}},
		{"no hints ignores the scene", []spans.Span{hintScene}, Options{IgnoreHints: true}, nil},
		{"no hints still cuts hidden", []spans.Span{hintScene, hidden(2, 1, 3*sec, 4*sec)}, Options{IgnoreHints: true},
			[]timeline.Segment{{From: 3 * sec, To: 4 * sec, Skip: true}}},
		{"speed flag replaces the speed hint", []spans.Span{hintScene}, Options{FlagSpeed: true},
			[]timeline.Segment{{From: 2 * sec, To: 5 * sec, IdleLimit: 500 * time.Millisecond, Hold: sec}}},
		{"all flags replace the hints", []spans.Span{hintScene}, Options{FlagSpeed: true, FlagIdleLimit: true, FlagHold: true}, nil},
		{"show hidden plays the hidden span", []spans.Span{hidden(1, 0, 2*sec, 3*sec)}, Options{ShowHidden: true}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			p, err := Build(tt.found, tt.opts)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(p.Segments, tt.want) {
				t.Errorf("Segments = %+v, want %+v", p.Segments, tt.want)
			}
		})
	}
}

func TestBuildTrailingHiddenWithTail(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		found    []spans.Span
		opts     Options
		wantSegs []timeline.Segment
		wantB    []time.Duration
	}{
		{
			name:  "trailing hidden with output inside and EXIT after end extends past LastEvent and drops end boundary",
			found: []spans.Span{hidden(1, 0, 13*sec, 14*sec)},
			opts: Options{Tail: &Tail{
				HasVisible:  true,
				LastVisible: 13*sec + 500*time.Millisecond,
				LastEvent:   15 * sec,
			}},
			wantSegs: []timeline.Segment{{From: 13 * sec, To: 15*sec + 1, Skip: true}},
			wantB:    []time.Duration{13 * sec},
		},
		{
			name:  "middle hidden with visible output after end keeps end boundary",
			found: []spans.Span{hidden(1, 0, 2*sec, 3*sec)},
			opts: Options{Tail: &Tail{
				HasVisible:  true,
				LastVisible: 5 * sec,
				LastEvent:   6 * sec,
			}},
			wantSegs: []timeline.Segment{{From: 2 * sec, To: 3 * sec, Skip: true}},
			wantB:    []time.Duration{2 * sec, 3 * sec},
		},
		{
			name:  "show hidden ignores trailing hidden tail",
			found: []spans.Span{hidden(1, 0, 13*sec, 14*sec)},
			opts: Options{
				ShowHidden: true,
				Tail: &Tail{
					HasVisible:  true,
					LastVisible: 13*sec + 500*time.Millisecond,
					LastEvent:   15 * sec,
				},
			},
			wantSegs: nil,
			wantB:    nil,
		},
		{
			name:  "trailing hidden with no visible output in recording",
			found: []spans.Span{hidden(1, 0, sec, 2*sec)},
			opts: Options{Tail: &Tail{
				HasVisible: false,
				LastEvent:  3 * sec,
			}},
			wantSegs: []timeline.Segment{{From: sec, To: 3*sec + 1, Skip: true}},
			wantB:    []time.Duration{sec},
		},
		{
			name: "trailing hidden ending at enclosing scene end drops shared end boundary and preserves hold",
			found: []spans.Span{
				scene(1, sec, 5*sec, event.SpanHints{Speed: 2000, Hold: sec}),
				hidden(2, 1, 3*sec, 5*sec),
			},
			opts: Options{Tail: &Tail{
				HasVisible:  true,
				LastVisible: 4 * sec,
				LastEvent:   6 * sec,
			}},
			wantSegs: []timeline.Segment{
				{From: sec, To: 3 * sec, Speed: 2},
				{From: 3 * sec, To: 6*sec + 1, Speed: 2, Skip: true, Hold: sec},
			},
			wantB: []time.Duration{sec, 3 * sec},
		},
		{
			name: "trailing hidden inside scene that ends later folds scene hold and drops tail boundaries",
			found: []spans.Span{
				scene(1, sec, 6*sec, event.SpanHints{Speed: 2000, Hold: sec}),
				hidden(2, 1, 3*sec, 4*sec),
			},
			opts: Options{Tail: &Tail{
				HasVisible:  true,
				LastVisible: 3*sec + 500*time.Millisecond,
				LastEvent:   7 * sec,
			}},
			wantSegs: []timeline.Segment{
				{From: sec, To: 3 * sec, Speed: 2},
				{From: 3 * sec, To: 7*sec + 1, Speed: 2, Skip: true, Hold: sec},
			},
			wantB: []time.Duration{sec, 3 * sec},
		},
		{
			name: "two adjacent trailing hidden spans merge and drop internal and end boundaries",
			found: []spans.Span{
				hidden(1, 0, 2*sec, 3*sec),
				hidden(2, 0, 3*sec, 4*sec),
			},
			opts: Options{Tail: &Tail{
				HasVisible:  true,
				LastVisible: 3*sec + 500*time.Millisecond,
				LastEvent:   5 * sec,
			}},
			wantSegs: []timeline.Segment{{From: 2 * sec, To: 5*sec + 1, Skip: true}},
			wantB:    []time.Duration{2 * sec},
		},
		{
			name:  "unclosed trailing hidden extends past LastEvent",
			found: []spans.Span{{ID: 1, Type: event.SpanHidden, Start: 2 * sec, End: 4 * sec, Open: true}},
			opts: Options{Tail: &Tail{
				HasVisible:  true,
				LastVisible: 4 * sec,
				LastEvent:   4 * sec,
			}},
			wantSegs: []timeline.Segment{{From: 2 * sec, To: 4*sec + 1, Skip: true}},
			wantB:    []time.Duration{2 * sec},
		},
		{
			name:  "no-hints still trims trailing hidden",
			found: []spans.Span{scene(1, 0, 5*sec, allHints), hidden(2, 1, 3*sec, 4*sec)},
			opts: Options{
				IgnoreHints: true,
				Tail: &Tail{
					HasVisible:  true,
					LastVisible: 3*sec + 500*time.Millisecond,
					LastEvent:   5 * sec,
				},
			},
			wantSegs: []timeline.Segment{{From: 3 * sec, To: 5*sec + 1, Skip: true}},
			wantB:    []time.Duration{3 * sec},
		},
		{
			name:  "LastVisible at zero with trailing hidden later",
			found: []spans.Span{hidden(1, 0, 2*sec, 3*sec)},
			opts: Options{Tail: &Tail{
				HasVisible:  true,
				LastVisible: 0,
				LastEvent:   4 * sec,
			}},
			wantSegs: []timeline.Segment{{From: 2 * sec, To: 4*sec + 1, Skip: true}},
			wantB:    []time.Duration{2 * sec},
		},
		{
			name:  "LastEvent before lastHiddenEnd leaves plan unchanged",
			found: []spans.Span{hidden(1, 0, 2*sec, 4*sec)},
			opts: Options{Tail: &Tail{
				HasVisible:  true,
				LastVisible: 3 * sec,
				LastEvent:   3 * sec,
			}},
			wantSegs: []timeline.Segment{{From: 2 * sec, To: 4 * sec, Skip: true}},
			wantB:    []time.Duration{2 * sec, 4 * sec},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			p, err := Build(tt.found, tt.opts)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(p.Segments, tt.wantSegs) {
				t.Errorf("Segments = %+v, want %+v", p.Segments, tt.wantSegs)
			}
			if !reflect.DeepEqual(p.Boundaries, tt.wantB) {
				t.Errorf("Boundaries = %v, want %v", p.Boundaries, tt.wantB)
			}
		})
	}
}

func namedScene(id uint64, name string, from, to time.Duration, h event.SpanHints) spans.Span {
	return spans.Span{ID: id, Type: event.SpanScene, Name: name, Hints: h, Start: from, End: to}
}

func TestBuildSceneSelection(t *testing.T) {
	t.Parallel()
	in := []spans.Span{
		namedScene(1, "intro", 1*sec, 3*sec, event.SpanHints{Speed: 2000}),
		hidden(2, 1, 2*sec, 2*sec+500*time.Millisecond),
		namedScene(3, "demo", 4*sec, 9*sec, event.SpanHints{Speed: 4000, Idle: 500 * time.Millisecond, Hold: sec}),
		hidden(4, 3, 5*sec, 6*sec),
		namedScene(5, "outro", 10*sec, 12*sec, event.SpanHints{Speed: 3000}),
	}
	tail := &Tail{HasVisible: true, LastVisible: 11 * sec, LastEvent: 12 * sec}

	tests := []struct {
		name     string
		found    []spans.Span
		opts     Options
		wantSegs []timeline.Segment
		wantB    []time.Duration
		wantFrom time.Duration
		wantTo   time.Duration
	}{
		{
			name:  "selects middle scene with hints and inner hidden",
			found: in,
			opts:  Options{Scene: "demo", Tail: tail},
			wantSegs: []timeline.Segment{
				{From: 0, To: 4 * sec, Skip: true},
				{From: 4 * sec, To: 5 * sec, Speed: 4, IdleLimit: 500 * time.Millisecond},
				{From: 5 * sec, To: 6 * sec, Speed: 4, IdleLimit: 500 * time.Millisecond, Skip: true},
				{From: 6 * sec, To: 9 * sec, Speed: 4, IdleLimit: 500 * time.Millisecond, Hold: sec},
				{From: 9 * sec, To: 12*sec + 1, Skip: true},
			},
			wantB:    []time.Duration{4 * sec, 5 * sec, 6 * sec, 9 * sec},
			wantFrom: 4 * sec,
			wantTo:   9 * sec,
		},
		{
			name:  "show hidden reveals hidden spans inside scene only",
			found: in,
			opts:  Options{Scene: "demo", ShowHidden: true, Tail: tail},
			wantSegs: []timeline.Segment{
				{From: 0, To: 4 * sec, Skip: true},
				{From: 4 * sec, To: 9 * sec, Speed: 4, IdleLimit: 500 * time.Millisecond, Hold: sec},
				{From: 9 * sec, To: 12*sec + 1, Skip: true},
			},
			wantB:    []time.Duration{4 * sec, 9 * sec},
			wantFrom: 4 * sec,
			wantTo:   9 * sec,
		},
		{
			name:  "no hints keeps scene window and inner hidden cut",
			found: in,
			opts:  Options{Scene: "demo", IgnoreHints: true, Tail: tail},
			wantSegs: []timeline.Segment{
				{From: 0, To: 4 * sec, Skip: true},
				{From: 5 * sec, To: 6 * sec, Skip: true},
				{From: 9 * sec, To: 12*sec + 1, Skip: true},
			},
			wantB:    []time.Duration{4 * sec, 5 * sec, 6 * sec, 9 * sec},
			wantFrom: 4 * sec,
			wantTo:   9 * sec,
		},
		{
			name:  "no hints and show hidden still restricts to scene",
			found: in,
			opts:  Options{Scene: "demo", IgnoreHints: true, ShowHidden: true, Tail: tail},
			wantSegs: []timeline.Segment{
				{From: 0, To: 4 * sec, Skip: true},
				{From: 9 * sec, To: 12*sec + 1, Skip: true},
			},
			wantB:    []time.Duration{4 * sec, 9 * sec},
			wantFrom: 4 * sec,
			wantTo:   9 * sec,
		},
		{
			name:  "explicit speed and hold flags drop matching hints inside scene",
			found: in,
			opts:  Options{Scene: "demo", FlagSpeed: true, FlagHold: true, Tail: tail},
			wantSegs: []timeline.Segment{
				{From: 0, To: 4 * sec, Skip: true},
				{From: 4 * sec, To: 5 * sec, IdleLimit: 500 * time.Millisecond},
				{From: 5 * sec, To: 6 * sec, IdleLimit: 500 * time.Millisecond, Skip: true},
				{From: 6 * sec, To: 9 * sec, IdleLimit: 500 * time.Millisecond},
				{From: 9 * sec, To: 12*sec + 1, Skip: true},
			},
			wantB:    []time.Duration{4 * sec, 5 * sec, 6 * sec, 9 * sec},
			wantFrom: 4 * sec,
			wantTo:   9 * sec,
		},
		{
			name:  "scene starting at zero emits no prefix skip",
			found: []spans.Span{namedScene(1, "open", 0, 3*sec, event.SpanHints{})},
			opts:  Options{Scene: "open", Tail: &Tail{HasVisible: true, LastVisible: 5 * sec, LastEvent: 6 * sec}},
			wantSegs: []timeline.Segment{
				{From: 3 * sec, To: 6*sec + 1, Skip: true},
			},
			wantB:    []time.Duration{3 * sec},
			wantFrom: 0,
			wantTo:   3 * sec,
		},
		{
			name:  "nil tail skips from scene end to MaxInt64",
			found: []spans.Span{namedScene(1, "only", 2*sec, 5*sec, event.SpanHints{})},
			opts:  Options{Scene: "only"},
			wantSegs: []timeline.Segment{
				{From: 0, To: 2 * sec, Skip: true},
				{From: 5 * sec, To: math.MaxInt64, Skip: true},
			},
			wantB:    []time.Duration{2 * sec, 5 * sec},
			wantFrom: 2 * sec,
			wantTo:   5 * sec,
		},
		{
			name: "trailing hidden inside selected scene extends skip and preserves hold",
			found: []spans.Span{
				namedScene(1, "demo", 2*sec, 8*sec, event.SpanHints{Speed: 2000, Hold: sec}),
				hidden(2, 1, 5*sec, 6*sec),
			},
			opts: Options{
				Scene: "demo",
				Tail:  &Tail{HasVisible: true, LastVisible: 5*sec + 500*time.Millisecond, LastEvent: 9 * sec},
			},
			wantSegs: []timeline.Segment{
				{From: 0, To: 2 * sec, Skip: true},
				{From: 2 * sec, To: 5 * sec, Speed: 2},
				{From: 5 * sec, To: 9*sec + 1, Speed: 2, Skip: true, Hold: sec},
			},
			wantB:    []time.Duration{2 * sec, 5 * sec},
			wantFrom: 2 * sec,
			wantTo:   8 * sec,
		},
		{
			name: "plain hidden touching scene start and end merges with prefix and suffix skips",
			found: []spans.Span{
				namedScene(1, "demo", 2*sec, 8*sec, event.SpanHints{}),
				hidden(2, 1, 2*sec, 3*sec),
				hidden(3, 1, 7*sec, 8*sec),
			},
			opts: Options{
				Scene: "demo",
				Tail:  &Tail{HasVisible: true, LastVisible: 10 * sec, LastEvent: 10 * sec},
			},
			wantSegs: []timeline.Segment{
				{From: 0, To: 3 * sec, Skip: true},
				{From: 7 * sec, To: 10*sec + 1, Skip: true},
			},
			wantB:    []time.Duration{3 * sec, 7 * sec},
			wantFrom: 2 * sec,
			wantTo:   8 * sec,
		},
		{
			name: "hidden straddling scene bounds is clipped cleanly without overlap error",
			found: []spans.Span{
				namedScene(1, "demo", 2*sec, 6*sec, event.SpanHints{Speed: 2000}),
				hidden(2, 0, 1*sec, 3*sec),
				hidden(3, 0, 5*sec, 7*sec),
			},
			opts: Options{
				Scene: "demo",
				Tail:  &Tail{HasVisible: true, LastVisible: 8 * sec, LastEvent: 8 * sec},
			},
			wantSegs: []timeline.Segment{
				{From: 0, To: 2 * sec, Skip: true},
				{From: 2 * sec, To: 3 * sec, Speed: 2, Skip: true},
				{From: 3 * sec, To: 5 * sec, Speed: 2},
				{From: 5 * sec, To: 6 * sec, Speed: 2, Skip: true},
				{From: 6 * sec, To: 8*sec + 1, Skip: true},
			},
			wantB:    []time.Duration{2 * sec, 3 * sec, 5 * sec, 6 * sec},
			wantFrom: 2 * sec,
			wantTo:   6 * sec,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			p, err := Build(tt.found, tt.opts)
			if err != nil {
				t.Fatalf("Build() error = %v", err)
			}
			if !reflect.DeepEqual(p.Segments, tt.wantSegs) {
				t.Errorf("Segments = %+v, want %+v", p.Segments, tt.wantSegs)
			}
			if !reflect.DeepEqual(p.Boundaries, tt.wantB) {
				t.Errorf("Boundaries = %v, want %v", p.Boundaries, tt.wantB)
			}
			if !p.HasScene || p.SceneFrom != tt.wantFrom || p.SceneTo != tt.wantTo {
				t.Errorf("scene bounds = (%v, %v, %v), want (true, %v, %v)", p.HasScene, p.SceneFrom, p.SceneTo, tt.wantFrom, tt.wantTo)
			}
		})
	}
}

func TestBuildSceneErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		found     []spans.Span
		scene     string
		wantParts []string
	}{
		{
			name:      "no scenes at all",
			found:     []spans.Span{hidden(1, 0, sec, 2*sec)},
			scene:     "demo",
			wantParts: []string{`"demo"`, "no scenes"},
		},
		{
			name:      "only unnamed scenes",
			found:     []spans.Span{namedScene(1, "", sec, 2*sec, event.SpanHints{})},
			scene:     "demo",
			wantParts: []string{`"demo"`, "no named scenes"},
		},
		{
			name: "missing scene lists available unique names in order",
			found: []spans.Span{
				namedScene(1, "intro", 0, sec, event.SpanHints{}),
				namedScene(2, "demo", sec, 2*sec, event.SpanHints{}),
				namedScene(3, "intro", 2*sec, 3*sec, event.SpanHints{}),
			},
			scene:     "missing",
			wantParts: []string{`"missing"`, "intro, demo"},
		},
		{
			name: "duplicate scene name is ambiguous",
			found: []spans.Span{
				namedScene(1, "demo", 0, sec, event.SpanHints{}),
				namedScene(2, "demo", 2*sec, 3*sec, event.SpanHints{}),
			},
			scene:     "demo",
			wantParts: []string{`"demo"`, "2 scenes", "unique"},
		},
		{
			name:      "empty scene is rejected",
			found:     []spans.Span{namedScene(1, "empty", 2*sec, 2*sec, event.SpanHints{})},
			scene:     "empty",
			wantParts: []string{`"empty"`, "empty"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, err := Build(tt.found, Options{Scene: tt.scene})
			if err == nil {
				t.Fatalf("Build(scene=%q) succeeded, want error", tt.scene)
			}
			for _, part := range tt.wantParts {
				if !strings.Contains(err.Error(), part) {
					t.Errorf("error %q does not contain %q", err.Error(), part)
				}
			}
		})
	}
}

func TestBuildDedicatedTrim(t *testing.T) {
	t.Parallel()
	tail := &Tail{HasVisible: true, LastVisible: 9 * sec, LastEvent: 10 * sec}
	tests := []struct {
		name     string
		found    []spans.Span
		opts     Options
		wantSegs []timeline.Segment
		wantB    []time.Duration
	}{
		{
			name: "trim in and out with no spans",
			opts: Options{TrimIn: 2 * sec, TrimOut: 8 * sec, Tail: tail},
			wantSegs: []timeline.Segment{
				{From: 0, To: 2 * sec, Skip: true},
				{From: 8 * sec, To: 10*sec + 1, Skip: true},
			},
			wantB: []time.Duration{2 * sec},
		},
		{
			name:  "trim applies even with IgnoreHints and ShowHidden",
			found: []spans.Span{scene(1, 0, 10*sec, allHints), hidden(2, 1, 3*sec, 5*sec)},
			opts:  Options{IgnoreHints: true, ShowHidden: true, TrimIn: 2 * sec, TrimOut: 8 * sec, Tail: tail},
			wantSegs: []timeline.Segment{
				{From: 0, To: 2 * sec, Skip: true},
				{From: 8 * sec, To: 10*sec + 1, Skip: true},
			},
			wantB: []time.Duration{2 * sec},
		},
		{
			name:  "trim overlapping hidden span merges cleanly without FlattenSegments error",
			found: []spans.Span{hidden(1, 0, 1*sec, 3*sec), hidden(2, 0, 7*sec, 9*sec)},
			opts:  Options{TrimIn: 2 * sec, TrimOut: 8 * sec, Tail: tail},
			wantSegs: []timeline.Segment{
				{From: 0, To: 3 * sec, Skip: true},
				{From: 7 * sec, To: 10*sec + 1, Skip: true},
			},
			wantB: []time.Duration{2 * sec, 3 * sec, 7 * sec},
		},
		{
			name:  "trim crossing scene splits scene and drops trimmed-out hold",
			found: []spans.Span{scene(1, 0, 10*sec, event.SpanHints{Speed: 2000, Hold: sec})},
			opts:  Options{TrimIn: 2 * sec, TrimOut: 8 * sec, Tail: tail},
			wantSegs: []timeline.Segment{
				{From: 0, To: 2 * sec, Skip: true},
				{From: 2 * sec, To: 8 * sec, Speed: 2},
				{From: 8 * sec, To: 10*sec + 1, Skip: true},
			},
			wantB: []time.Duration{2 * sec},
		},
		{
			name: "trim out at or after LastEvent skips nothing when Tail known",
			opts: Options{TrimIn: 1 * sec, TrimOut: 11 * sec, Tail: tail},
			wantSegs: []timeline.Segment{
				{From: 0, To: 1 * sec, Skip: true},
			},
			wantB: []time.Duration{1 * sec},
		},
		{
			name:     "inverted trim is ignored",
			opts:     Options{TrimIn: 8 * sec, TrimOut: 2 * sec, Tail: tail},
			wantSegs: nil,
			wantB:    nil,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			p, err := Build(tt.found, tt.opts)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(p.Segments, tt.wantSegs) {
				t.Errorf("Segments = %+v, want %+v", p.Segments, tt.wantSegs)
			}
			if !reflect.DeepEqual(p.Boundaries, tt.wantB) {
				t.Errorf("Boundaries = %v, want %v", p.Boundaries, tt.wantB)
			}
		})
	}
}

func TestBuildSceneWithDedicatedTrim(t *testing.T) {
	t.Parallel()
	tail := &Tail{HasVisible: true, LastVisible: 9 * sec, LastEvent: 10 * sec}
	trailingTail := &Tail{HasVisible: true, LastVisible: 5 * sec, LastEvent: 10 * sec}
	tests := []struct {
		name     string
		found    []spans.Span
		opts     Options
		wantSegs []timeline.Segment
		wantB    []time.Duration
		wantFrom time.Duration
		wantTo   time.Duration
	}{
		{
			name:  "trim completely before scene yields empty window and single skip",
			found: []spans.Span{namedScene(1, "demo", 2*sec, 8*sec, event.SpanHints{Speed: 2000, Hold: sec})},
			opts:  Options{Scene: "demo", TrimOut: 1 * sec, Tail: tail},
			wantSegs: []timeline.Segment{
				{From: 0, To: 10*sec + 1, Skip: true},
			},
			wantB:    nil,
			wantFrom: 2 * sec,
			wantTo:   2 * sec,
		},
		{
			name:  "trim completely after scene yields empty window and single skip",
			found: []spans.Span{namedScene(1, "demo", 2*sec, 8*sec, event.SpanHints{Speed: 2000, Hold: sec})},
			opts:  Options{Scene: "demo", TrimIn: 9 * sec, Tail: tail},
			wantSegs: []timeline.Segment{
				{From: 0, To: 10*sec + 1, Skip: true},
			},
			wantB:    []time.Duration{9 * sec},
			wantFrom: 2 * sec,
			wantTo:   2 * sec,
		},
		{
			name:  "trim ending at scene start yields empty window",
			found: []spans.Span{namedScene(1, "demo", 2*sec, 8*sec, event.SpanHints{})},
			opts:  Options{Scene: "demo", TrimOut: 2 * sec, Tail: tail},
			wantSegs: []timeline.Segment{
				{From: 0, To: 10*sec + 1, Skip: true},
			},
			wantB:    nil,
			wantFrom: 2 * sec,
			wantTo:   2 * sec,
		},
		{
			name:  "trim starting at scene end yields empty window",
			found: []spans.Span{namedScene(1, "demo", 2*sec, 8*sec, event.SpanHints{})},
			opts:  Options{Scene: "demo", TrimIn: 8 * sec, Tail: tail},
			wantSegs: []timeline.Segment{
				{From: 0, To: 10*sec + 1, Skip: true},
			},
			wantB:    []time.Duration{8 * sec},
			wantFrom: 2 * sec,
			wantTo:   2 * sec,
		},
		{
			name:  "trim clips scene start and end and drops clipped hold",
			found: []spans.Span{namedScene(1, "demo", 2*sec, 8*sec, event.SpanHints{Speed: 2000, Hold: sec})},
			opts:  Options{Scene: "demo", TrimIn: 3 * sec, TrimOut: 7 * sec, Tail: tail},
			wantSegs: []timeline.Segment{
				{From: 0, To: 3 * sec, Skip: true},
				{From: 3 * sec, To: 7 * sec, Speed: 2},
				{From: 7 * sec, To: 10*sec + 1, Skip: true},
			},
			wantB:    []time.Duration{3 * sec},
			wantFrom: 3 * sec,
			wantTo:   7 * sec,
		},
		{
			name: "trim clips scene while keeping inner hidden span",
			found: []spans.Span{
				namedScene(1, "demo", 2*sec, 8*sec, event.SpanHints{}),
				hidden(2, 1, 4*sec, 5*sec),
			},
			opts: Options{Scene: "demo", TrimIn: 3 * sec, TrimOut: 7 * sec, Tail: tail},
			wantSegs: []timeline.Segment{
				{From: 0, To: 3 * sec, Skip: true},
				{From: 4 * sec, To: 5 * sec, Skip: true},
				{From: 7 * sec, To: 10*sec + 1, Skip: true},
			},
			wantB:    []time.Duration{3 * sec, 4 * sec, 5 * sec},
			wantFrom: 3 * sec,
			wantTo:   7 * sec,
		},
		{
			name: "trim overlapping inner hidden span merges cleanly and clips window",
			found: []spans.Span{
				namedScene(1, "demo", 2*sec, 8*sec, event.SpanHints{}),
				hidden(2, 1, 4*sec, 6*sec),
			},
			opts: Options{Scene: "demo", TrimIn: 5 * sec, TrimOut: 7 * sec, Tail: tail},
			wantSegs: []timeline.Segment{
				{From: 0, To: 6 * sec, Skip: true},
				{From: 7 * sec, To: 10*sec + 1, Skip: true},
			},
			wantB:    []time.Duration{5 * sec, 6 * sec},
			wantFrom: 5 * sec,
			wantTo:   7 * sec,
		},
		{
			name: "trailing hidden hold preserved when TrimOut is strictly after scene end",
			found: []spans.Span{
				namedScene(1, "demo", 2*sec, 8*sec, event.SpanHints{Speed: 2000, Hold: sec}),
				hidden(2, 1, 6*sec, 8*sec),
			},
			opts: Options{Scene: "demo", TrimOut: 9 * sec, Tail: trailingTail},
			wantSegs: []timeline.Segment{
				{From: 0, To: 2 * sec, Skip: true},
				{From: 2 * sec, To: 6 * sec, Speed: 2},
				{From: 6 * sec, To: 10*sec + 1, Speed: 2, Skip: true, Hold: sec},
			},
			wantB:    []time.Duration{2 * sec, 6 * sec},
			wantFrom: 2 * sec,
			wantTo:   8 * sec,
		},
		{
			name: "trailing hidden hold preserved when TrimOut equals scene end",
			found: []spans.Span{
				namedScene(1, "demo", 2*sec, 8*sec, event.SpanHints{Speed: 2000, Hold: sec}),
				hidden(2, 1, 6*sec, 8*sec),
			},
			opts: Options{Scene: "demo", TrimOut: 8 * sec, Tail: trailingTail},
			wantSegs: []timeline.Segment{
				{From: 0, To: 2 * sec, Skip: true},
				{From: 2 * sec, To: 6 * sec, Speed: 2},
				{From: 6 * sec, To: 10*sec + 1, Speed: 2, Skip: true, Hold: sec},
			},
			wantB:    []time.Duration{2 * sec, 6 * sec},
			wantFrom: 2 * sec,
			wantTo:   8 * sec,
		},
		{
			name: "trailing hidden hold dropped when TrimOut cuts before scene end",
			found: []spans.Span{
				namedScene(1, "demo", 2*sec, 8*sec, event.SpanHints{Speed: 2000, Hold: sec}),
				hidden(2, 1, 6*sec, 8*sec),
			},
			opts: Options{Scene: "demo", TrimOut: 7 * sec, Tail: trailingTail},
			wantSegs: []timeline.Segment{
				{From: 0, To: 2 * sec, Skip: true},
				{From: 2 * sec, To: 6 * sec, Speed: 2},
				{From: 6 * sec, To: 10*sec + 1, Speed: 2, Skip: true},
			},
			wantB:    []time.Duration{2 * sec, 6 * sec},
			wantFrom: 2 * sec,
			wantTo:   7 * sec,
		},
		{
			name: "trailing hidden hold not doubled when TrimOut is past LastEvent",
			found: []spans.Span{
				namedScene(1, "demo", 2*sec, 8*sec, event.SpanHints{Speed: 2000, Hold: sec}),
				hidden(2, 1, 6*sec, 8*sec),
			},
			opts: Options{Scene: "demo", TrimOut: 11 * sec, Tail: trailingTail},
			wantSegs: []timeline.Segment{
				{From: 0, To: 2 * sec, Skip: true},
				{From: 2 * sec, To: 6 * sec, Speed: 2},
				{From: 6 * sec, To: 10*sec + 1, Speed: 2, Skip: true, Hold: sec},
			},
			wantB:    []time.Duration{2 * sec, 6 * sec},
			wantFrom: 2 * sec,
			wantTo:   8 * sec,
		},
		{
			name: "trailing hidden hold preserved when TrimIn leaves visible prefix and TrimOut is past scene end",
			found: []spans.Span{
				namedScene(1, "demo", 2*sec, 8*sec, event.SpanHints{Speed: 2000, Hold: sec}),
				hidden(2, 1, 6*sec, 8*sec),
			},
			opts: Options{Scene: "demo", TrimIn: 3 * sec, TrimOut: 9 * sec, Tail: trailingTail},
			wantSegs: []timeline.Segment{
				{From: 0, To: 3 * sec, Skip: true},
				{From: 3 * sec, To: 6 * sec, Speed: 2},
				{From: 6 * sec, To: 10*sec + 1, Speed: 2, Skip: true, Hold: sec},
			},
			wantB:    []time.Duration{3 * sec, 6 * sec},
			wantFrom: 3 * sec,
			wantTo:   8 * sec,
		},
		{
			name:  "inverted trim with scene is ignored and keeps full scene window",
			found: []spans.Span{namedScene(1, "demo", 2*sec, 8*sec, event.SpanHints{Speed: 2000})},
			opts:  Options{Scene: "demo", TrimIn: 7 * sec, TrimOut: 3 * sec, Tail: tail},
			wantSegs: []timeline.Segment{
				{From: 0, To: 2 * sec, Skip: true},
				{From: 2 * sec, To: 8 * sec, Speed: 2},
				{From: 8 * sec, To: 10*sec + 1, Skip: true},
			},
			wantB:    []time.Duration{2 * sec, 8 * sec},
			wantFrom: 2 * sec,
			wantTo:   8 * sec,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			p, err := Build(tt.found, tt.opts)
			if err != nil {
				t.Fatalf("Build() error = %v", err)
			}
			if !reflect.DeepEqual(p.Segments, tt.wantSegs) {
				t.Errorf("Segments = %+v, want %+v", p.Segments, tt.wantSegs)
			}
			if !reflect.DeepEqual(p.Boundaries, tt.wantB) {
				t.Errorf("Boundaries = %v, want %v", p.Boundaries, tt.wantB)
			}
			if !p.HasScene || p.SceneFrom != tt.wantFrom || p.SceneTo != tt.wantTo {
				t.Errorf("scene bounds = (%v, %v, %v), want (true, %v, %v)", p.HasScene, p.SceneFrom, p.SceneTo, tt.wantFrom, tt.wantTo)
			}
		})
	}
}
