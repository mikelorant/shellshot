package edit

import (
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/mikelorant/shellshot/internal/recording/bin"
	"github.com/mikelorant/shellshot/internal/recording/bin/event"
	"github.com/mikelorant/shellshot/internal/recording/bin/head"
	"github.com/mikelorant/shellshot/internal/snapshot"
)

func TestLoadIndexHydratesDocAndFrames(t *testing.T) {
	t.Parallel()

	theme := &head.Theme{
		FG: head.Color{R: 230, G: 230, B: 230},
		BG: head.Color{R: 15, G: 18, B: 24},
	}
	meta := map[string]string{
		"author":       "alice",
		MetaTrimInKey:  strconv.FormatInt(int64(200*time.Millisecond), 10),
		MetaTrimOutKey: strconv.FormatInt(int64(1800*time.Millisecond), 10),
	}
	hd := head.Head{
		Cols:   40,
		Rows:   10,
		TickNS: head.DefaultTickNS,
		Argv:   []string{"demo"},
	}

	path := writeTestRecording(t, "indexed.shot", hd, bin.WriterOptions{
		Theme:         theme,
		Meta:          meta,
		CoalesceTicks: 0,
	}, 0o644, func(w *bin.Writer) {
		if err := w.Span(0, event.Span{
			Op: event.SpanBegin, ID: 1, Type: event.SpanScene, Name: "intro",
			Hints: event.SpanHints{Speed: 1500},
		}); err != nil {
			t.Fatal(err)
		}
		if err := w.Output(100*time.Millisecond, []byte("hello")); err != nil {
			t.Fatal(err)
		}
		if err := w.Span(500*time.Millisecond, event.Span{
			Op: event.SpanBegin, ID: 2, Type: event.SpanHidden, Parent: 1, Name: "secret",
		}); err != nil {
			t.Fatal(err)
		}
		if err := w.Output(700*time.Millisecond, []byte(" pw")); err != nil {
			t.Fatal(err)
		}
		if err := w.Span(1*time.Second, event.Span{Op: event.SpanEnd, ID: 2}); err != nil {
			t.Fatal(err)
		}
		if err := w.Output(1200*time.Millisecond, []byte(" world")); err != nil {
			t.Fatal(err)
		}
		if err := w.Span(1500*time.Millisecond, event.Span{Op: event.SpanEnd, ID: 1}); err != nil {
			t.Fatal(err)
		}
		if err := w.Exit(2*time.Second, 0); err != nil {
			t.Fatal(err)
		}
	})

	idx, err := LoadIndex(path, 0) // defaults to defaultIndexFPS (30)
	if err != nil {
		t.Fatalf("LoadIndex() error = %v", err)
	}
	if idx.Path != path {
		t.Errorf("Path = %q, want %q", idx.Path, path)
	}
	if !reflect.DeepEqual(idx.Head, hd) {
		t.Errorf("Head = %+v, want %+v", idx.Head, hd)
	}
	if !reflect.DeepEqual(idx.Theme, theme) {
		t.Errorf("Theme = %+v, want %+v", idx.Theme, theme)
	}
	if !maps.Equal(idx.Meta, meta) {
		t.Errorf("Meta = %v, want %v", idx.Meta, meta)
	}
	if idx.Truncated() {
		t.Errorf("Truncated() = true, want false")
	}
	if idx.CacheCapped() {
		t.Errorf("CacheCapped() = true, want false")
	}
	if idx.Duration() != 2*time.Second {
		t.Errorf("Duration() = %v, want 2s", idx.Duration())
	}
	if idx.Doc == nil {
		t.Fatal("Doc is nil")
	}
	if idx.Doc.Duration != 2*time.Second {
		t.Errorf("Doc.Duration = %v, want 2s", idx.Doc.Duration)
	}
	if idx.Doc.Dirty() || idx.Doc.SavedRev != idx.Doc.Rev {
		t.Errorf("Doc dirty=%v Rev=%d SavedRev=%d, want clean", idx.Doc.Dirty(), idx.Doc.Rev, idx.Doc.SavedRev)
	}
	wantTrim := Trim{In: 200 * time.Millisecond, Out: 1800 * time.Millisecond}
	if idx.Doc.Trim != wantTrim {
		t.Errorf("Doc.Trim = %+v, want %+v", idx.Doc.Trim, wantTrim)
	}
	if idx.Doc.Tail == nil || !idx.Doc.Tail.HasVisible || idx.Doc.Tail.LastVisible != 1200*time.Millisecond || idx.Doc.Tail.LastEvent != 2*time.Second {
		t.Errorf("Doc.Tail = %+v, want HasVisible=true LastVisible=1.2s LastEvent=2s", idx.Doc.Tail)
	}
	if len(idx.Doc.Spans) != 2 {
		t.Fatalf("len(Doc.Spans) = %d, want 2 (%+v)", len(idx.Doc.Spans), idx.Doc.Spans)
	}
	if idx.Doc.Spans[0].Type != event.SpanScene || idx.Doc.Spans[0].Name != "intro" || idx.Doc.Spans[0].Hints.Speed != 1500 {
		t.Errorf("Doc.Spans[0] = %+v", idx.Doc.Spans[0])
	}
	if idx.Doc.Spans[1].Type != event.SpanHidden || idx.Doc.Spans[1].Name != "secret" || idx.Doc.Spans[1].Parent != idx.Doc.Spans[0].ID {
		t.Errorf("Doc.Spans[1] = %+v", idx.Doc.Spans[1])
	}
	if idx.FrameCount() < 4 {
		t.Fatalf("FrameCount() = %d, want >= 4", idx.FrameCount())
	}

	frEnd, ok := idx.FrameAt(2 * time.Second)
	if !ok {
		t.Fatal("FrameAt(2s) returned false")
	}
	if got := strings.TrimSpace(frEnd.Snap.Text()); got != "hello pw world" {
		t.Errorf("final frame text = %q, want %q", got, "hello pw world")
	}
}

func TestLoadIndexTruncatedTail(t *testing.T) {
	t.Parallel()

	src := writeTestRecording(t, "trunc.shot", head.Head{
		Cols:   20,
		Rows:   5,
		TickNS: head.DefaultTickNS,
	}, bin.WriterOptions{CoalesceTicks: 0}, 0o644, func(w *bin.Writer) {
		if err := w.Output(100*time.Millisecond, []byte("ok")); err != nil {
			t.Fatal(err)
		}
		if err := w.Exit(500*time.Millisecond, 0); err != nil {
			t.Fatal(err)
		}
	})

	data, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	// Append a torn partial chunk header so bin.Reader yields ErrTruncated after the valid block.
	torn := append(data, 0x10, 0x00, 0x00, 0x00, 'E', 'V')
	tornPath := filepath.Join(t.TempDir(), "torn.shot")
	if err := os.WriteFile(tornPath, torn, 0o644); err != nil {
		t.Fatal(err)
	}

	idx, err := LoadIndex(tornPath, 30)
	if err != nil {
		t.Fatalf("LoadIndex(torn) error = %v", err)
	}
	if !idx.Truncated() {
		t.Errorf("Truncated() = false, want true")
	}
	if idx.FrameCount() < 2 {
		t.Errorf("FrameCount() = %d, want >= 2", idx.FrameCount())
	}
	fr, ok := idx.FrameAt(time.Second)
	if !ok {
		t.Fatal("FrameAt(1s) returned false")
	}
	if got := strings.TrimSpace(fr.Snap.Text()); got != "ok" {
		t.Errorf("text = %q, want %q", got, "ok")
	}
}

func TestIndexFrameAtBoundaries(t *testing.T) {
	t.Parallel()

	var empty *Index
	if _, ok := empty.FrameAt(0); ok {
		t.Error("nil Index FrameAt returned ok=true")
	}
	if _, ok := (&Index{}).FrameAt(0); ok {
		t.Error("empty Index FrameAt returned ok=true")
	}

	snap := func(line string) snapshot.Snapshot {
		return snapshot.Snapshot{Cols: 10, Rows: 1, Lines: []string{line}}
	}
	idx := &Index{
		frames: []IndexedFrame{
			{At: 0, Snap: snap("f0")},
			{At: 100 * time.Millisecond, Snap: snap("f1a")},
			{At: 100 * time.Millisecond, Snap: snap("f1b")},
			{At: 250 * time.Millisecond, Snap: snap("f2")},
			{At: 500 * time.Millisecond, Snap: snap("f3")},
		},
		duration: 500 * time.Millisecond,
	}

	tests := []struct {
		name string
		at   time.Duration
		want string
	}{
		{"before start", -50 * time.Millisecond, "f0"},
		{"exact start", 0, "f0"},
		{"between start and f1", 50 * time.Millisecond, "f0"},
		{"exact duplicate timestamp picks latest", 100 * time.Millisecond, "f1b"},
		{"between f1 and f2", 249 * time.Millisecond, "f1b"},
		{"exact middle", 250 * time.Millisecond, "f2"},
		{"between f2 and f3", 400 * time.Millisecond, "f2"},
		{"exact end", 500 * time.Millisecond, "f3"},
		{"past end", 2 * time.Second, "f3"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := idx.FrameAt(tc.at)
			if !ok {
				t.Fatalf("FrameAt(%v) returned ok=false", tc.at)
			}
			if got.Snap.Text() != tc.want {
				t.Errorf("FrameAt(%v) = %q, want %q", tc.at, got.Snap.Text(), tc.want)
			}
		})
	}
}

func TestIndexVisibilityNavigation(t *testing.T) {
	t.Parallel()

	dur := 10 * time.Second
	doc := &Doc{
		Duration: dur,
		Trim: Trim{
			In:  1 * time.Second,
			Out: 9 * time.Second,
		},
		Spans: []SpanItem{
			{ID: 1, Type: event.SpanScene, Start: 0, End: dur},
			{ID: 2, Type: event.SpanHidden, Parent: 1, Start: 3 * time.Second, End: 5 * time.Second},
			// Hidden span touching Trim.In boundary.
			{ID: 3, Type: event.SpanHidden, Parent: 1, Start: 500 * time.Millisecond, End: 2 * time.Second},
		},
	}
	idx := &Index{duration: dur, Doc: doc}

	// IsVisible checks with showHidden=false (both Trim and SpanHidden apply).
	visFalse := []struct {
		at   time.Duration
		want bool
	}{
		{-1, false},
		{0, false},
		{500 * time.Millisecond, false},
		{1 * time.Second, false},
		{1500 * time.Millisecond, false},
		{2 * time.Second, true},
		{3*time.Second - 1, true},
		{3 * time.Second, false},
		{4 * time.Second, false},
		{5 * time.Second, true},
		{9*time.Second - 1, true},
		{9 * time.Second, false},
		{10 * time.Second, false},
		{11 * time.Second, false},
	}
	for _, tc := range visFalse {
		if got := idx.IsVisible(tc.at, doc, false); got != tc.want {
			t.Errorf("IsVisible(%v, showHidden=false) = %v, want %v", tc.at, got, tc.want)
		}
	}

	// IsVisible checks with showHidden=true (Trim still applies, SpanHidden does not).
	visTrue := []struct {
		at   time.Duration
		want bool
	}{
		{0, false},
		{1*time.Second - 1, false},
		{1 * time.Second, true},
		{1500 * time.Millisecond, true},
		{4 * time.Second, true},
		{9*time.Second - 1, true},
		{9 * time.Second, false},
		{10 * time.Second, false},
	}
	for _, tc := range visTrue {
		if got := idx.IsVisible(tc.at, doc, true); got != tc.want {
			t.Errorf("IsVisible(%v, showHidden=true) = %v, want %v", tc.at, got, tc.want)
		}
	}

	// NextVisibleTime.
	nextCases := []struct {
		at         time.Duration
		showHidden bool
		want       time.Duration
		wantOK     bool
	}{
		{-time.Second, false, 2 * time.Second, true},
		{0, false, 2 * time.Second, true},
		{1500 * time.Millisecond, false, 2 * time.Second, true},
		{2500 * time.Millisecond, false, 2500 * time.Millisecond, true},
		{3 * time.Second, false, 5 * time.Second, true},
		{4 * time.Second, false, 5 * time.Second, true},
		{5 * time.Second, false, 5 * time.Second, true},
		{9 * time.Second, false, 0, false},
		{11 * time.Second, false, 0, false},
		{0, true, 1 * time.Second, true},
		{1500 * time.Millisecond, true, 1500 * time.Millisecond, true},
		{4 * time.Second, true, 4 * time.Second, true},
		{9 * time.Second, true, 0, false},
	}
	for _, tc := range nextCases {
		got, ok := idx.NextVisibleTime(tc.at, doc, tc.showHidden)
		if ok != tc.wantOK || got != tc.want {
			t.Errorf("NextVisibleTime(%v, showHidden=%v) = (%v, %v), want (%v, %v)", tc.at, tc.showHidden, got, ok, tc.want, tc.wantOK)
		}
		if ok && !idx.IsVisible(got, doc, tc.showHidden) {
			t.Errorf("NextVisibleTime(%v, showHidden=%v) returned non-visible %v", tc.at, tc.showHidden, got)
		}
	}

	// PrevVisibleTime.
	prevCases := []struct {
		at         time.Duration
		showHidden bool
		want       time.Duration
		wantOK     bool
	}{
		{-time.Second, false, 0, false},
		{1500 * time.Millisecond, false, 0, false},
		{2 * time.Second, false, 2 * time.Second, true},
		{4 * time.Second, false, 3*time.Second - 1, true},
		{5 * time.Second, false, 5 * time.Second, true},
		{10 * time.Second, false, 9*time.Second - 1, true},
		{1500 * time.Millisecond, true, 1500 * time.Millisecond, true},
		{1*time.Second - 1, true, 0, false},
		{4 * time.Second, true, 4 * time.Second, true},
		{10 * time.Second, true, 9*time.Second - 1, true},
	}
	for _, tc := range prevCases {
		got, ok := idx.PrevVisibleTime(tc.at, doc, tc.showHidden)
		if ok != tc.wantOK || got != tc.want {
			t.Errorf("PrevVisibleTime(%v, showHidden=%v) = (%v, %v), want (%v, %v)", tc.at, tc.showHidden, got, ok, tc.want, tc.wantOK)
		}
		if ok && !idx.IsVisible(got, doc, tc.showHidden) {
			t.Errorf("PrevVisibleTime(%v, showHidden=%v) returned non-visible %v", tc.at, tc.showHidden, got)
		}
	}
}

func TestIndexTrailingHiddenAndEmptyTrim(t *testing.T) {
	t.Parallel()

	dur := 5 * time.Second
	doc := &Doc{
		Duration: dur,
		Spans: []SpanItem{
			{ID: 1, Type: event.SpanHidden, Start: 3 * time.Second, End: dur},
		},
	}
	idx := &Index{duration: dur, Doc: doc}

	if idx.IsVisible(dur, doc, false) {
		t.Errorf("IsVisible(dur, showHidden=false) = true, want false when trailing hidden reaches dur")
	}
	if got, ok := idx.NextVisibleTime(3*time.Second, doc, false); ok {
		t.Errorf("NextVisibleTime(3s, showHidden=false) = (%v, true), want false", got)
	}
	if !idx.IsVisible(dur, doc, true) {
		t.Errorf("IsVisible(dur, showHidden=true) = false, want true")
	}

	emptyTrim := &Doc{
		Duration: dur,
		Trim:     Trim{In: 2 * time.Second, Out: 2 * time.Second},
	}
	if idx.IsVisible(2*time.Second, emptyTrim, true) {
		t.Errorf("empty trim reported visible")
	}
	if _, ok := idx.NextVisibleTime(0, emptyTrim, true); ok {
		t.Errorf("empty trim NextVisibleTime returned ok=true")
	}
	if _, ok := idx.PrevVisibleTime(dur, emptyTrim, true); ok {
		t.Errorf("empty trim PrevVisibleTime returned ok=true")
	}
}
