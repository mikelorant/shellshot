package edit

import (
	"bytes"
	"maps"
	"math"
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
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatalf("os.Stat(%s): %v", path, err)
	}
	if idx.FileSize <= 0 || idx.FileSize != fi.Size() {
		t.Errorf("FileSize = %d, want %d (> 0)", idx.FileSize, fi.Size())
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
	if got, ok := idx.PrevVisibleTime(dur, doc, false); !ok || got != 3*time.Second-1 {
		t.Errorf("PrevVisibleTime(dur, showHidden=false) = (%v, %v), want (%v, true)", got, ok, 3*time.Second-1)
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

func TestActivityBucketsFromRecording(t *testing.T) {
	t.Parallel()

	hd := head.Head{
		Cols:   80,
		Rows:   24,
		TickNS: head.DefaultTickNS,
		Flags:  head.FlagInputRecorded,
	}
	quiet := bytes.Repeat([]byte("a"), 10)
	burst := bytes.Repeat([]byte("b"), 1000)
	path := writeTestRecording(t, "activity.shot", hd, bin.WriterOptions{CoalesceTicks: 0}, 0o644, func(w *bin.Writer) {
		// Non-KindOut events in quiet regions must not add output activity.
		if err := w.Input(300*time.Millisecond, []byte("ignored-input")); err != nil {
			t.Fatal(err)
		}
		if err := w.Output(1250*time.Millisecond, quiet); err != nil {
			t.Fatal(err)
		}
		if err := w.Resize(2500*time.Millisecond, 90, 30, 0, 0); err != nil {
			t.Fatal(err)
		}
		if err := w.Output(4300*time.Millisecond, burst); err != nil {
			t.Fatal(err)
		}
		if err := w.Output(7*time.Second, nil); err != nil {
			t.Fatal(err)
		}
		if err := w.Exit(10*time.Second, 0); err != nil {
			t.Fatal(err)
		}
	})

	idx, err := LoadIndex(path, 30)
	if err != nil {
		t.Fatalf("LoadIndex() error = %v", err)
	}

	full := idx.ActivityBuckets(10, 0, 10*time.Second)
	if len(full) != 10 {
		t.Fatalf("len(full) = %d, want 10", len(full))
	}
	for i, v := range full {
		if v < 0 || v > 1 || math.IsNaN(v) {
			t.Errorf("full[%d] = %v, want in [0, 1]", i, v)
		}
	}
	if full[4] != 1 {
		t.Errorf("full[4] (burst) = %v, want 1", full[4])
	}
	wantQuiet := math.Sqrt(10.0 / 1000.0)
	if math.Abs(full[1]-wantQuiet) > 0.05 {
		t.Errorf("full[1] (quiet) = %v, want ~%v", full[1], wantQuiet)
	}
	if !(full[4] > full[1] && full[1] > 0) {
		t.Errorf("expected burst > quiet > 0, got burst=%v quiet=%v", full[4], full[1])
	}
	for _, i := range []int{0, 2, 3, 5, 6, 7, 8, 9} {
		if full[i] != 0 {
			t.Errorf("full[%d] (silent) = %v, want 0", i, full[i])
		}
	}

	// Zooming into the quiet segment re-normalizes against the window max.
	zoomQuiet := idx.ActivityBuckets(10, 1*time.Second, 2*time.Second)
	if len(zoomQuiet) != 10 {
		t.Fatalf("len(zoomQuiet) = %d, want 10", len(zoomQuiet))
	}
	if zoomQuiet[2] != 1 {
		t.Errorf("zoomQuiet[2] (1.25s) = %v, want 1 (full=%v)", zoomQuiet[2], zoomQuiet)
	}
	for i, v := range zoomQuiet {
		if i != 2 && v != 0 {
			t.Errorf("zoomQuiet[%d] = %v, want 0 (full=%v)", i, v, zoomQuiet)
		}
	}

	// Zooming into an empty region returns a zero-filled slice (not nil).
	zoomEmpty := idx.ActivityBuckets(5, 6*time.Second, 8*time.Second)
	if len(zoomEmpty) != 5 {
		t.Fatalf("len(zoomEmpty) = %d, want 5", len(zoomEmpty))
	}
	for i, v := range zoomEmpty {
		if v != 0 {
			t.Errorf("zoomEmpty[%d] = %v, want 0", i, v)
		}
	}

	// Range extending beyond [0, duration] keeps timeline alignment.
	wide := idx.ActivityBuckets(20, -5*time.Second, 15*time.Second)
	if len(wide) != 20 {
		t.Fatalf("len(wide) = %d, want 20", len(wide))
	}
	if wide[9] != 1 {
		t.Errorf("wide[9] (4s..5s) = %v, want 1", wide[9])
	}
	if math.Abs(wide[6]-wantQuiet) > 0.05 {
		t.Errorf("wide[6] (1s..2s) = %v, want ~%v", wide[6], wantQuiet)
	}
	for _, i := range []int{0, 1, 2, 3, 4, 15, 16, 17, 18, 19} {
		if wide[i] != 0 {
			t.Errorf("wide[%d] (outside recording) = %v, want 0", i, wide[i])
		}
	}
}

func TestActivityBucketsEdgeCases(t *testing.T) {
	t.Parallel()

	var nilIdx *Index
	if got := nilIdx.ActivityBuckets(10, 0, time.Second); got != nil {
		t.Errorf("nil Index ActivityBuckets = %v, want nil", got)
	}

	hd := head.Head{Cols: 20, Rows: 5, TickNS: head.DefaultTickNS}

	// Zero-output recording.
	noOutPath := writeTestRecording(t, "no-out.shot", hd, bin.WriterOptions{CoalesceTicks: 0}, 0o644, func(w *bin.Writer) {
		if err := w.Resize(100*time.Millisecond, 30, 10, 0, 0); err != nil {
			t.Fatal(err)
		}
		if err := w.Output(200*time.Millisecond, nil); err != nil {
			t.Fatal(err)
		}
		if err := w.Exit(1*time.Second, 0); err != nil {
			t.Fatal(err)
		}
	})
	noOutIdx, err := LoadIndex(noOutPath, 30)
	if err != nil {
		t.Fatalf("LoadIndex(no-out) error = %v", err)
	}
	if got := noOutIdx.ActivityBuckets(8, 0, noOutIdx.Duration()); got != nil {
		t.Errorf("zero-output ActivityBuckets = %v, want nil", got)
	}

	// Zero-duration recording with no output.
	zeroDurPath := writeTestRecording(t, "zero-dur.shot", hd, bin.WriterOptions{CoalesceTicks: 0}, 0o644, func(w *bin.Writer) {
		if err := w.Exit(0, 0); err != nil {
			t.Fatal(err)
		}
	})
	zeroDurIdx, err := LoadIndex(zeroDurPath, 30)
	if err != nil {
		t.Fatalf("LoadIndex(zero-dur) error = %v", err)
	}
	if got := zeroDurIdx.ActivityBuckets(8, 0, time.Second); got != nil {
		t.Errorf("zero-duration ActivityBuckets = %v, want nil", got)
	}

	// Zero-duration recording with output at t=0.
	zeroDurOutPath := writeTestRecording(t, "zero-dur-out.shot", hd, bin.WriterOptions{CoalesceTicks: 0}, 0o644, func(w *bin.Writer) {
		if err := w.Output(0, []byte("hi")); err != nil {
			t.Fatal(err)
		}
		if err := w.Exit(0, 0); err != nil {
			t.Fatal(err)
		}
	})
	zeroDurOutIdx, err := LoadIndex(zeroDurOutPath, 30)
	if err != nil {
		t.Fatalf("LoadIndex(zero-dur-out) error = %v", err)
	}
	if got := zeroDurOutIdx.ActivityBuckets(4, 0, 0); got != nil {
		t.Errorf("zero-duration start==end ActivityBuckets = %v, want nil", got)
	}
	gotZeroOut := zeroDurOutIdx.ActivityBuckets(4, 0, time.Second)
	if len(gotZeroOut) != 4 || gotZeroOut[0] != 1 || gotZeroOut[1] != 0 || gotZeroOut[2] != 0 || gotZeroOut[3] != 0 {
		t.Errorf("zero-duration output [0, 1s] = %v, want [1 0 0 0]", gotZeroOut)
	}

	// Invalid args on a non-empty index.
	validPath := writeTestRecording(t, "valid.shot", hd, bin.WriterOptions{CoalesceTicks: 0}, 0o644, func(w *bin.Writer) {
		if err := w.Output(500*time.Millisecond, []byte("data")); err != nil {
			t.Fatal(err)
		}
		if err := w.Exit(1*time.Second, 0); err != nil {
			t.Fatal(err)
		}
	})
	validIdx, err := LoadIndex(validPath, 30)
	if err != nil {
		t.Fatalf("LoadIndex(valid) error = %v", err)
	}
	for _, tc := range []struct {
		name       string
		n          int
		start, end time.Duration
	}{
		{"n zero", 0, 0, time.Second},
		{"n negative", -3, 0, time.Second},
		{"start equals end", 4, 500 * time.Millisecond, 500 * time.Millisecond},
		{"start after end", 4, time.Second, 0},
	} {
		if got := validIdx.ActivityBuckets(tc.n, tc.start, tc.end); got != nil {
			t.Errorf("%s: got %v, want nil", tc.name, got)
		}
	}

	// Window completely before 0 or past histogram span returns zeros.
	for _, tc := range []struct {
		name       string
		start, end time.Duration
	}{
		{"before start", -5 * time.Second, -time.Second},
		{"after end", 10 * time.Second, 20 * time.Second},
	} {
		got := validIdx.ActivityBuckets(4, tc.start, tc.end)
		if len(got) != 4 {
			t.Fatalf("%s: len = %d, want 4", tc.name, len(got))
		}
		for i, v := range got {
			if v != 0 {
				t.Errorf("%s: got[%d] = %v, want 0", tc.name, i, v)
			}
		}
	}

	// Trailing event sitting exactly on duration when bucketNS divides duration.
	var h activityHistogram
	const exactDur = 1024 * time.Nanosecond
	h.add(exactDur, 42)
	trailingIdx := &Index{duration: exactDur, activity: h}
	// b0 == 1024ns == exactDur.
	gotTrail := trailingIdx.ActivityBuckets(4, 0, exactDur)
	if len(gotTrail) != 4 || gotTrail[3] != 1 || gotTrail[0] != 0 || gotTrail[1] != 0 || gotTrail[2] != 0 {
		t.Errorf("trailing exact boundary [0, dur] = %v, want [0 0 0 1]", gotTrail)
	}
	gotAfterTrail := trailingIdx.ActivityBuckets(4, exactDur, 2*exactDur)
	if len(gotAfterTrail) != 4 || gotAfterTrail[0] != 1 || gotAfterTrail[1] != 0 || gotAfterTrail[2] != 0 || gotAfterTrail[3] != 0 {
		t.Errorf("trailing exact boundary [dur, 2*dur] = %v, want [1 0 0 0]", gotAfterTrail)
	}

	// Folding conserves byte total even up to MaxInt64 without overflow.
	var fold activityHistogram
	fold.add(-5, 3)
	fold.add(0, 7)
	fold.add(time.Second, 11)
	fold.add(time.Duration(math.MaxInt64), 13)
	var sum int64
	for _, c := range fold.buckets {
		sum += c
	}
	if sum != fold.total || fold.total != 34 {
		t.Errorf("folded histogram sum=%d total=%d, want 34", sum, fold.total)
	}
}

func TestActivityBucketsAlignWithTimeToCol(t *testing.T) {
	t.Parallel()

	const (
		trackW = 118
		dur    = 24395700 * time.Microsecond // 24.3957s
	)
	track := Rect{X: 0, W: trackW}

	// Verify isolated spikes match TimeToCol, including the 3.6363s burst
	// from shellshot-20261224-200523.shot and the boundary timestamps.
	spikes := []time.Duration{
		0,
		150 * time.Millisecond,
		3636300 * time.Microsecond, // 3.6363s
		3670 * time.Millisecond,
		3700 * time.Millisecond,
		12197850 * time.Microsecond,
		20 * time.Second,
		dur,
	}
	for _, spike := range spikes {
		var h activityHistogram
		// Fold to full recording duration so bucketNS matches LoadIndex.
		h.add(dur, 1)
		h.buckets = [activityBuckets]int64{}
		h.total = 0
		h.add(spike, 500)

		idx := &Index{duration: dur, activity: h}
		got := idx.ActivityBuckets(trackW, 0, dur)
		if len(got) != trackW {
			t.Fatalf("spike %v: len = %d, want %d", spike, len(got), trackW)
		}
		peakCol := 0
		for i := 1; i < len(got); i++ {
			if got[i] > got[peakCol] {
				peakCol = i
			}
		}
		wantCol := TimeToCol(spike, track, 0, dur)
		if peakCol != wantCol || got[peakCol] != 1 {
			t.Errorf("spike %v: peakCol=%d (val=%v), want TimeToCol=%d", spike, peakCol, got[peakCol], wantCol)
		}

		// Single-column window must put all activity in bin 0.
		one := idx.ActivityBuckets(1, 0, dur)
		if len(one) != 1 || one[0] != 1 {
			t.Errorf("spike %v: ActivityBuckets(1) = %v, want [1]", spike, one)
		}
	}
}

func TestLoadIndexCapturesMarksInOrder(t *testing.T) {
	t.Parallel()

	hd := head.Head{
		Cols:   80,
		Rows:   24,
		TickNS: head.DefaultTickNS,
	}
	want := []Mark{
		{At: 500 * time.Millisecond, Label: "start"},
		{At: 2 * time.Second, Label: "checkpoint é"},
		{At: 4500 * time.Millisecond, Label: ""},
	}
	path := writeTestRecording(t, "marks.shot", hd, bin.WriterOptions{CoalesceTicks: 0}, 0o644, func(w *bin.Writer) {
		if err := w.Output(0, []byte("boot\r\n")); err != nil {
			t.Fatal(err)
		}
		for _, m := range want {
			if err := w.Mark(m.At, m.Label); err != nil {
				t.Fatal(err)
			}
		}
		if err := w.Exit(6*time.Second, 0); err != nil {
			t.Fatal(err)
		}
	})

	idx, err := LoadIndex(path, 30)
	if err != nil {
		t.Fatalf("LoadIndex() error = %v", err)
	}
	if len(idx.Marks) != len(want) {
		t.Fatalf("len(idx.Marks) = %d, want %d (%+v)", len(idx.Marks), len(want), idx.Marks)
	}
	for i, w := range want {
		if idx.Marks[i] != w {
			t.Errorf("idx.Marks[%d] = %+v, want %+v", i, idx.Marks[i], w)
		}
	}
}
