package cli

import (
	"bytes"
	"image"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	kettek "github.com/kettek/apng"

	"github.com/mikelorant/shellshot/internal/recording/bin"
	"github.com/mikelorant/shellshot/internal/recording/bin/event"
	"github.com/mikelorant/shellshot/internal/recording/bin/head"
)

// The span fixtures put every event on the 100ms sampling grid of --fps 10,
// so frame times are exact and the expected delays below are plain sums.

const spanFPS = "10"

func ms(n int) time.Duration { return time.Duration(n) * time.Millisecond }

func spanBegin(id uint64, typ event.SpanType, parent uint64, name string, h event.SpanHints) event.Span {
	return event.Span{Op: event.SpanBegin, ID: id, Type: typ, Parent: parent, Name: name, Hints: h}
}

func spanEnd(id uint64) event.Span { return event.Span{Op: event.SpanEnd, ID: id} }

// spanRecording writes a 10x2 recording; fill adds the events.
func spanRecording(t *testing.T, fill func(w *bin.Writer)) string {
	t.Helper()
	data := buildRecording(t, head.Head{Cols: 10, Rows: 2}, bin.WriterOptions{}, func(w *bin.Writer, _ *bytes.Buffer) { fill(w) })
	return writeFile(t, "spans.shot", data)
}

func out(t *testing.T, w *bin.Writer, at int, s string) {
	t.Helper()
	must(t, w.Output(ms(at), []byte(s)))
}

func span(t *testing.T, w *bin.Writer, at int, s event.Span) {
	t.Helper()
	must(t, w.Span(ms(at), s))
}

// sceneHintRecording has one scene [200ms, 1200ms) with the given hints.
//
//	t=100 "a"  200 scene begin  300 "b"  1000 "c"  1200 scene end  1400 "d"  exit
func sceneHintRecording(t *testing.T, h event.SpanHints, withSpans bool) string {
	return spanRecording(t, func(w *bin.Writer) {
		out(t, w, 100, "a")
		if withSpans {
			span(t, w, 200, spanBegin(1, event.SpanScene, 0, "main", h))
		}
		out(t, w, 300, "b")
		out(t, w, 1000, "c")
		if withSpans {
			span(t, w, 1200, spanEnd(1))
		}
		out(t, w, 1400, "d")
		must(t, w.Exit(ms(1400), 0))
	})
}

// hiddenRecording hides [200ms, 600ms), in which "b" and "c" are printed.
//
//	t=100 "a"  200 hidden begin  300 "b"  500 "c"  600 hidden end  800 "d"  exit
func hiddenRecording(t *testing.T) string {
	return spanRecording(t, func(w *bin.Writer) {
		out(t, w, 100, "a")
		span(t, w, 200, spanBegin(1, event.SpanHidden, 0, "", event.SpanHints{}))
		out(t, w, 300, "b")
		out(t, w, 500, "c")
		span(t, w, 600, spanEnd(1))
		out(t, w, 800, "d")
		must(t, w.Exit(ms(800), 0))
	})
}

// exportSpans runs export on in with --fps 10, --keep-leading-blank (these
// recordings open on a short blank screen that the delays below include) and
// extra flags and returns the decoded animation.
func exportSpans(t *testing.T, in string, flags ...string) (kettek.APNG, string) {
	t.Helper()
	outPath := filepath.Join(t.TempDir(), "out.png")
	args := append([]string{in, "-o", outPath, "--fps", spanFPS, "--keep-leading-blank"}, flags...)
	code, stderr := runExportCmd(t, args...)
	if code != 0 {
		t.Fatalf("export %v: exit %d, stderr %q", flags, code, stderr)
	}
	return decodeAnimatedPNG(t, outPath), stderr
}

// delaysOf returns the frame delays of a.
func delaysOf(a kettek.APNG) []time.Duration {
	var d []time.Duration
	for _, f := range a.Frames {
		den := f.DelayDenominator
		if den == 0 {
			den = 100
		}
		d = append(d, time.Duration(f.DelayNumerator)*time.Second/time.Duration(den))
	}
	return d
}

func sum(ds []time.Duration) (total time.Duration) {
	for _, d := range ds {
		total += d
	}
	return total
}

func checkDelays(t *testing.T, a kettek.APNG, wantMS ...int) {
	t.Helper()
	var want []time.Duration
	for _, m := range wantMS {
		want = append(want, ms(m))
	}
	got := delaysOf(a)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("delays = %v (total %v), want %v (total %v)", got, sum(got), want, sum(want))
	}
}

func TestExportSceneSpeedHintShortensTheScene(t *testing.T) {
	t.Parallel()
	in := sceneHintRecording(t, event.SpanHints{Speed: 4000}, true)

	// Screens: blank, "a", "ab", "abc", "abcd". Without hints the delays are
	// 100 100+100 700 200+200 and the 2s hold: 3400ms.
	plain, _ := exportSpans(t, in, "--no-hints")
	checkDelays(t, plain, 100, 200, 700, 400, 2000)

	// Inside [200, 1200) every delay is a quarter: 25 175 50 on top of the
	// unscaled 100 100 200.
	scaled, _ := exportSpans(t, in)
	checkDelays(t, scaled, 100, 125, 175, 250, 2000)
	if got, want := sum(delaysOf(scaled)), ms(2650); got != want {
		t.Errorf("total = %v, want %v", got, want)
	}
}

func TestExportSceneIdleAndHoldHints(t *testing.T) {
	t.Parallel()
	in := sceneHintRecording(t, event.SpanHints{Speed: 4000, Idle: ms(200), Hold: ms(500)}, true)
	// "ab" is shown 700ms in the scene, capped to 200 and quartered: 50. The
	// hold lands on "abc", the last screen before the scene end.
	a, _ := exportSpans(t, in)
	checkDelays(t, a, 100, 125, 50, 750, 2000)
}

func TestExportFlagsBeatTheirHints(t *testing.T) {
	t.Parallel()
	in := sceneHintRecording(t, event.SpanHints{Speed: 4000, Idle: ms(200), Hold: ms(500)}, true)
	tests := []struct {
		name  string
		flags []string
		want  []int
	}{
		// The speed hint is replaced by 2x everywhere; idle and hold hints stay.
		{"speed", []string{"--speed", "2"}, []int{50, 100, 100, 700, 2000}},
		// The idle hint is replaced by 10s; speed and hold hints stay.
		{"idle-limit", []string{"--idle-limit", "10s"}, []int{100, 125, 175, 750, 2000}},
		// The hold hint is dropped and the last screen stays for 1s; the
		// others stay.
		{"hold", []string{"--hold", "1s"}, []int{100, 125, 50, 250, 1000}},
		// An explicit flag at its default value still beats the hint.
		{"speed 1", []string{"--speed", "1"}, []int{100, 200, 200, 400 + 500, 2000}},
		{"all", []string{"--speed", "1", "--idle-limit", "2s", "--hold", "2s"}, []int{100, 200, 700, 400, 2000}},
	}
	for _, tt := range tests {
		a, _ := exportSpans(t, in, tt.flags...)
		t.Run(tt.name, func(t *testing.T) { checkDelays(t, a, tt.want...) })
	}
}

func TestExportNoHintsIgnoresSceneHintsButNotHiddenSpans(t *testing.T) {
	t.Parallel()
	in := spanRecording(t, func(w *bin.Writer) {
		out(t, w, 100, "a")
		span(t, w, 200, spanBegin(1, event.SpanScene, 0, "main", event.SpanHints{Speed: 4000, Hold: sec}))
		out(t, w, 300, "b")
		span(t, w, 400, spanBegin(2, event.SpanHidden, 1, "", event.SpanHints{}))
		out(t, w, 500, "c")
		span(t, w, 800, spanEnd(2))
		out(t, w, 1000, "d")
		span(t, w, 1200, spanEnd(1))
		out(t, w, 1400, "e")
		must(t, w.Exit(ms(1400), 0))
	})
	// Screens: blank 100, a 200 (100..300), ab 100 (300..400), abc cut,
	// abc 200 (800..1000), abcd 400 (1000..1400), abcde 2000.
	a, _ := exportSpans(t, in, "--no-hints")
	checkDelays(t, a, 100, 200, 100, 200, 400, 2000)
}

const sec = time.Second

func TestExportHiddenSpanIsCutAndNextFrameShowsPostSpanScreen(t *testing.T) {
	t.Parallel()
	in := hiddenRecording(t)

	// blank 100, "a" 100 (100..200), then the hidden 200..600 is cut and
	// "abc" is shown from 600 for 200, then "abcd" for the 2s hold.
	a, _ := exportSpans(t, in)
	checkDelays(t, a, 100, 100, 200, 2000)
	if got, want := sum(delaysOf(a)), ms(2400); got != want {
		t.Errorf("total = %v, want %v", got, want)
	}

	// --show-hidden: nothing is cut, so the screens "ab" and "abc" appear.
	shown, _ := exportSpans(t, in, "--show-hidden")
	checkDelays(t, shown, 100, 200, 200, 300, 2000)

	// The frame after the hidden span is the "abc" screen: the same pixels as
	// the "abc" frame of the uncut export, not "a" and not "abcd".
	if len(a.Frames) != 4 || len(shown.Frames) != 5 {
		t.Fatalf("frames = %d and %d, want 4 and 5", len(a.Frames), len(shown.Frames))
	}
	if !samePixels(compose(t, a, 2), compose(t, shown, 3)) {
		t.Error("frame after the hidden span is not the post-span screen")
	}
	if samePixels(compose(t, a, 2), compose(t, a, 1)) {
		t.Error("the frame after the hidden span equals the frame before it")
	}
}

func samePixels(a, b *image.RGBA) bool { return a.Rect == b.Rect && bytes.Equal(a.Pix, b.Pix) }

func TestExportHiddenInsideScene(t *testing.T) {
	t.Parallel()
	in := spanRecording(t, func(w *bin.Writer) {
		out(t, w, 100, "a")
		span(t, w, 200, spanBegin(1, event.SpanScene, 0, "main", event.SpanHints{Speed: 2000}))
		out(t, w, 300, "b")
		span(t, w, 400, spanBegin(2, event.SpanHidden, 1, "", event.SpanHints{}))
		out(t, w, 500, "c")
		span(t, w, 800, spanEnd(2))
		out(t, w, 1000, "d")
		span(t, w, 1200, spanEnd(1))
		out(t, w, 1400, "e")
		must(t, w.Exit(ms(1400), 0))
	})
	// blank 100; "a" 100 + 100/2; "ab" 100/2 (300..400, then cut to 800);
	// "abc" 200/2 (800..1000); "abcd" 200/2 + 200 (1000..1200..1400);
	// "abcde" 2000.
	a, _ := exportSpans(t, in)
	checkDelays(t, a, 100, 150, 50, 100, 300, 2000)
	if got, want := sum(delaysOf(a)), ms(2700); got != want {
		t.Errorf("total = %v, want %v", got, want)
	}
}

// A recorder that was killed leaves a scene open: it ends at the last event.
func TestExportOpenSpanEndsAtLastEvent(t *testing.T) {
	t.Parallel()
	in := spanRecording(t, func(w *bin.Writer) {
		out(t, w, 100, "a")
		span(t, w, 200, spanBegin(1, event.SpanScene, 0, "main", event.SpanHints{Speed: 4000}))
		out(t, w, 300, "b")
		out(t, w, 1000, "c")
	})
	// blank 100; "a" 100 + 100/4; "ab" 700/4; "abc" is the last frame: the
	// 2s hold.
	a, stderr := exportSpans(t, in)
	checkDelays(t, a, 100, 125, 175, 2000)
	if !strings.Contains(stderr, "incomplete") {
		t.Errorf("stderr = %q, want the incomplete-recording note", stderr)
	}
}

func TestExportSpanFlagsAreAccepted(t *testing.T) {
	t.Parallel()
	in := sceneHintRecording(t, event.SpanHints{}, true)
	for _, args := range [][]string{{"--no-hints"}, {"--show-hidden"}, {"--scene", "main"}} {
		exportSpans(t, in, args...)
	}
}

// Without spans (or with every span effect switched off) the output is the
// same bytes as before: no segments, no forced frames.
func TestExportWithoutSpansIsUnchanged(t *testing.T) {
	t.Parallel()
	plain := sceneHintRecording(t, event.SpanHints{}, false)
	base := mustRead(t, exportTo(t, plain))
	for _, flags := range [][]string{{"--no-hints"}, {"--show-hidden"}, {"--no-hints", "--show-hidden"}} {
		if got := mustRead(t, exportTo(t, plain, flags...)); !bytes.Equal(got, base) {
			t.Errorf("flags %v change the output of a recording without spans", flags)
		}
	}

	// A recording whose spans have no effect exports to the same bytes as the
	// recording without the span events.
	withSpans := sceneHintRecording(t, event.SpanHints{Speed: 4000, Idle: ms(200), Hold: ms(500)}, true)
	if got := mustRead(t, exportTo(t, withSpans, "--no-hints")); !bytes.Equal(got, base) {
		t.Error("--no-hints output differs from the recording without spans")
	}
	if got := mustRead(t, exportTo(t, withSpans, "--speed", "1", "--idle-limit", "2s", "--hold", "2s")); !bytes.Equal(got, base) {
		t.Error("explicit flags at their defaults differ from the recording without spans")
	}
	hidden := hiddenRecording(t)
	stripped := spanRecording(t, func(w *bin.Writer) {
		out(t, w, 100, "a")
		out(t, w, 300, "b")
		out(t, w, 500, "c")
		out(t, w, 800, "d")
		must(t, w.Exit(ms(800), 0))
	})
	if got, want := mustRead(t, exportTo(t, hidden, "--show-hidden")), mustRead(t, exportTo(t, stripped)); !bytes.Equal(got, want) {
		t.Error("--show-hidden output differs from the recording without spans")
	}
}

func exportTo(t *testing.T, in string, flags ...string) string {
	t.Helper()
	outPath := filepath.Join(t.TempDir(), "out.png")
	args := append([]string{in, "-o", outPath, "--fps", spanFPS, "--keep-leading-blank"}, flags...)
	if code, stderr := runExportCmd(t, args...); code != 0 {
		t.Fatalf("export %v: exit %d, stderr %q", flags, code, stderr)
	}
	return outPath
}

// A malformed SPAN payload ends the span list; the export still succeeds.
func TestExportMalformedSpanWarns(t *testing.T) {
	t.Parallel()
	in := spanRecording(t, func(w *bin.Writer) {
		out(t, w, 100, "a")
		must(t, w.WriteEvent(ms(200), event.KindSpan, []byte{1, 1}))
		out(t, w, 300, "b")
		must(t, w.Exit(ms(300), 0))
	})
	a, stderr := exportSpans(t, in)
	if !strings.Contains(stderr, "malformed span") || !strings.Contains(stderr, "ignored") {
		t.Errorf("stderr = %q, want a malformed-span warning", stderr)
	}
	checkDelays(t, a, 100, 200, 2000)
}

// trailingHiddenRecording prints "a", then enters a hidden span that prints
// "QUIT" before ending, with EXIT later and no visible output after the span.
//
//	t=100 "a"  200 hidden begin  300 "QUIT"  500 hidden end  800 exit
func trailingHiddenRecording(t *testing.T) string {
	t.Helper()
	return spanRecording(t, func(w *bin.Writer) {
		out(t, w, 100, "a")
		span(t, w, 200, spanBegin(1, event.SpanHidden, 0, "quit", event.SpanHints{}))
		out(t, w, 300, "QUIT")
		span(t, w, 500, spanEnd(1))
		must(t, w.Exit(ms(800), 0))
	})
}

func TestExportTrailingHiddenDoesNotLeakFinalFrame(t *testing.T) {
	t.Parallel()
	in := trailingHiddenRecording(t)

	// blank 100ms, "a" 100ms (100..200) + 2s hold. The hidden screen "aQUIT"
	// must not leak at 500ms (span end) or 800ms (EXIT).
	cut, _ := exportSpans(t, in)
	checkDelays(t, cut, 100, 2100)

	// --show-hidden still renders the full recording including "aQUIT"; the
	// screen does not change after 300ms, so 300..800 merges with the 2s hold.
	shown, _ := exportSpans(t, in, "--show-hidden")
	checkDelays(t, shown, 100, 200, 2500)

	if len(cut.Frames) != 2 || len(shown.Frames) != 3 {
		t.Fatalf("frames = %d and %d, want 2 and 3", len(cut.Frames), len(shown.Frames))
	}
	if !samePixels(compose(t, cut, 1), compose(t, shown, 1)) {
		t.Error("final frame of cut export does not match pre-hidden screen")
	}
	if samePixels(compose(t, cut, 1), compose(t, shown, 2)) {
		t.Error("final frame of cut export leaked the post-hidden screen")
	}
}

// multiSceneRecording has three scenes; "demo" runs at 2x with a hidden span
// inside it printing "SECRET" and erasing it, plus an event right at demo's End.
//
//	t=100 "a"
//	t=200 scene "intro" begin  300 "b"  500 scene "intro" end
//	t=600 scene "demo" begin (2x)  700 "c"
//	t=800 hidden begin  900 "SECRET"  1000 erase  1100 hidden end
//	t=1200 "d"  1400 scene "demo" end
//	t=1400 "E"  1600 scene "outro" begin  1700 "f"  1800 scene "outro" end  exit
func multiSceneRecording(t *testing.T) string {
	t.Helper()
	return spanRecording(t, func(w *bin.Writer) {
		out(t, w, 100, "a")
		span(t, w, 200, spanBegin(1, event.SpanScene, 0, "intro", event.SpanHints{}))
		out(t, w, 300, "b")
		span(t, w, 500, spanEnd(1))
		span(t, w, 600, spanBegin(2, event.SpanScene, 0, "demo", event.SpanHints{Speed: 2000}))
		out(t, w, 700, "c")
		span(t, w, 800, spanBegin(3, event.SpanHidden, 2, "", event.SpanHints{}))
		out(t, w, 900, "SECRET")
		out(t, w, 1000, "\x1b[6D\x1b[K")
		span(t, w, 1100, spanEnd(3))
		out(t, w, 1200, "d")
		span(t, w, 1400, spanEnd(2))
		out(t, w, 1400, "E")
		span(t, w, 1600, spanBegin(4, event.SpanScene, 0, "outro", event.SpanHints{}))
		out(t, w, 1700, "f")
		span(t, w, 1800, spanEnd(4))
		must(t, w.Exit(ms(1800), 0))
	})
}

func TestExportSceneRendersOnlySelectedScene(t *testing.T) {
	t.Parallel()
	in := multiSceneRecording(t)

	// Scene "demo" is [600, 1400) at 2x with hidden [800, 1100):
	//   600 "ab" (100/2 = 50ms)
	//   700 "abc" (100/2 = 50ms, then 800..1100 cut, then 1100..1200 = 100/2 = 50ms -> 100ms)
	//   1200 "abcd" (200/2 = 100ms + 2000ms hold -> 2100ms)
	// Event "E" at exact t=1400 and scene "outro" must not leak.
	a, _ := exportSpans(t, in, "--scene", "demo")
	checkDelays(t, a, 50, 100, 2100)

	// --show-hidden reveals the hidden frames inside "demo" while staying in [600, 1400):
	//   600 "ab" (50ms), 700 "abc" (100ms), 900 "abcSECRET" (50ms), 1000 "abc" (100ms), 1200 "abcd" (2100ms).
	shown, _ := exportSpans(t, in, "--scene", "demo", "--show-hidden")
	checkDelays(t, shown, 50, 100, 50, 100, 2100)

	// --no-hints drops the 2x speed hint inside "demo" while keeping hidden cut and scene bounds:
	//   600 "ab" (100ms), 700 "abc" (100+100 = 200ms), 1200 "abcd" (200+2000 = 2200ms).
	noHints, _ := exportSpans(t, in, "--scene", "demo", "--no-hints")
	checkDelays(t, noHints, 100, 200, 2200)

	// --no-hints --show-hidden --scene still restricts to "demo" (planSpans must not short-circuit).
	both, _ := exportSpans(t, in, "--scene", "demo", "--no-hints", "--show-hidden")
	checkDelays(t, both, 100, 200, 100, 200, 2200)

	// --speed 4 overrides the 2x hint inside "demo":
	//   600 "ab" (25ms), 700 "abc" (50ms), 1200 "abcd" (50+2000 = 2050ms).
	fast, _ := exportSpans(t, in, "--scene", "demo", "--speed", "4")
	checkDelays(t, fast, 25, 50, 2050)

	// First frame of "demo" matches the screen at t=600 ("ab"), and final frame
	// matches "abcd" (not "abcdE" at exact t=1400 or "abcdEf" after it).
	full, _ := exportSpans(t, in, "--no-hints", "--show-hidden")
	if !samePixels(compose(t, a, 0), compose(t, full, 2)) {
		t.Error("first frame of --scene demo does not match screen at scene start")
	}
	if !samePixels(compose(t, a, 2), compose(t, full, 6)) {
		t.Error("final frame of --scene demo does not match screen at scene end")
	}
	if samePixels(compose(t, a, 2), compose(t, full, 7)) {
		t.Error("final frame of --scene demo leaked the event at scene end")
	}
	if samePixels(compose(t, a, 2), compose(t, full, 8)) {
		t.Error("final frame of --scene demo leaked post-scene output")
	}
}

func TestExportSceneErrors(t *testing.T) {
	t.Parallel()
	in := multiSceneRecording(t)
	code, stderr := runExportCmd(t, in, "-o", filepath.Join(t.TempDir(), "out.png"), "--scene", "missing")
	if code == 0 || !strings.Contains(stderr, "intro, demo, outro") {
		t.Errorf("missing scene: exit %d, stderr %q, want error listing available scenes", code, stderr)
	}

	dup := spanRecording(t, func(w *bin.Writer) {
		span(t, w, 100, spanBegin(1, event.SpanScene, 0, "dup", event.SpanHints{}))
		out(t, w, 200, "a")
		span(t, w, 300, spanEnd(1))
		span(t, w, 400, spanBegin(2, event.SpanScene, 0, "dup", event.SpanHints{}))
		out(t, w, 500, "b")
		span(t, w, 600, spanEnd(2))
		must(t, w.Exit(ms(600), 0))
	})
	code, stderr = runExportCmd(t, dup, "-o", filepath.Join(t.TempDir(), "out.png"), "--scene", "dup")
	if code == 0 || !strings.Contains(stderr, "2 scenes") {
		t.Errorf("duplicate scene: exit %d, stderr %q, want duplicate-scene error", code, stderr)
	}

	code, stderr = runExportCmd(t, in, "-o", filepath.Join(t.TempDir(), "out.png"), "--scene", "")
	if code == 0 || !strings.Contains(stderr, "empty") {
		t.Errorf(`empty --scene "": exit %d, stderr %q, want empty scene error`, code, stderr)
	}

	code, stderr = runExportCmd(t, in, "-o", filepath.Join(t.TempDir(), "out.png"), "--scene", "", "--no-hints", "--show-hidden")
	if code == 0 || !strings.Contains(stderr, "empty") {
		t.Errorf(`empty --scene "" with --no-hints --show-hidden: exit %d, stderr %q, want empty scene error`, code, stderr)
	}

	empty := spanRecording(t, func(w *bin.Writer) {
		span(t, w, 100, spanBegin(1, event.SpanScene, 0, "empty", event.SpanHints{}))
		span(t, w, 100, spanEnd(1))
		must(t, w.Exit(ms(200), 0))
	})
	code, stderr = runExportCmd(t, empty, "-o", filepath.Join(t.TempDir(), "out.png"), "--scene", "empty")
	if code == 0 || !strings.Contains(stderr, "empty") {
		t.Errorf("empty scene: exit %d, stderr %q, want empty-scene error", code, stderr)
	}
}

func TestExportSceneIdleAndHoldOverrides(t *testing.T) {
	t.Parallel()
	in := spanRecording(t, func(w *bin.Writer) {
		out(t, w, 100, "a")
		span(t, w, 200, spanBegin(1, event.SpanScene, 0, "demo", event.SpanHints{Speed: 4000, Idle: ms(200), Hold: ms(500)}))
		out(t, w, 300, "b")
		out(t, w, 1000, "c")
		span(t, w, 1200, spanEnd(1))
		out(t, w, 1400, "d")
		must(t, w.Exit(ms(1400), 0))
	})

	// Default inside demo [200, 1200):
	//   200 "a" (100/4 = 25ms)
	//   300 "ab" (700ms capped to 200ms, /4 = 50ms)
	//   1000 "abc" (200/4 = 50ms + 500ms scene hold + 2000ms default hold = 2550ms)
	base, _ := exportSpans(t, in, "--scene", "demo")
	checkDelays(t, base, 25, 50, 2550)

	// --idle-limit 10s replaces the 200ms idle hint; speed (4x) and hold (500ms + 2000ms) stay.
	//   300 "ab" (700/4 = 175ms)
	noIdle, _ := exportSpans(t, in, "--scene", "demo", "--idle-limit", "10s")
	checkDelays(t, noIdle, 25, 175, 2550)

	// --hold 1s drops the 500ms scene hold and sets final hold to 1s; speed (4x) and idle (200ms) stay.
	//   1000 "abc" (200/4 = 50ms + 1000ms = 1050ms)
	overrideHold, _ := exportSpans(t, in, "--scene", "demo", "--hold", "1s")
	checkDelays(t, overrideHold, 25, 50, 1050)
}

func TestExportRespectsDedicatedTrimMetadata(t *testing.T) {
	t.Parallel()
	// t=100 "a" | trim-in=200 | 300 "b" | 400..600 hidden "c" | 700 "d" | trim-out=800 | 900 "Z" | exit 1000
	data := buildRecording(t, head.Head{Cols: 10, Rows: 2}, bin.WriterOptions{
		Meta: head.SetTrimMeta(nil, ms(200), ms(800)),
	}, func(w *bin.Writer, _ *bytes.Buffer) {
		out(t, w, 100, "a")
		out(t, w, 300, "b")
		span(t, w, 400, spanBegin(1, event.SpanHidden, 0, "", event.SpanHints{}))
		out(t, w, 500, "c")
		span(t, w, 600, spanEnd(1))
		out(t, w, 700, "d")
		out(t, w, 900, "Z")
		must(t, w.Exit(ms(1000), 0))
	})
	in := writeFile(t, "trimmed.shot", data)

	// Default export: skips [0, 200), hidden [400, 600), and [800, end].
	// Kept screens: 200 "a" (100ms), 300 "ab" (100ms), 600 "abc" (100ms), 700 "abcd" (100ms + 2s hold = 2100ms).
	def, _ := exportSpans(t, in)
	checkDelays(t, def, 100, 100, 100, 2100)

	// --show-hidden reveals hidden [400, 600) while keeping trim [0, 200) and [800, end].
	// Kept screens: 200 "a" (100ms), 300 "ab" (200ms), 500 "abc" (200ms), 700 "abcd" (100ms + 2s hold = 2100ms).
	shown, _ := exportSpans(t, in, "--show-hidden")
	checkDelays(t, shown, 100, 200, 200, 2100)

	// Even with --no-hints --show-hidden, trim remains applied (total 600ms + 2s hold).
	both, _ := exportSpans(t, in, "--no-hints", "--show-hidden")
	checkDelays(t, both, 100, 200, 200, 2100)

	// The trimmed-out "Z" frame must not appear in the final frame of any export.
	noTrimData := buildRecording(t, head.Head{Cols: 10, Rows: 2}, bin.WriterOptions{}, func(w *bin.Writer, _ *bytes.Buffer) {
		out(t, w, 100, "a")
		out(t, w, 300, "b")
		out(t, w, 500, "c")
		out(t, w, 700, "d")
		out(t, w, 900, "Z")
		must(t, w.Exit(ms(1000), 0))
	})
	full, _ := exportSpans(t, writeFile(t, "full.shot", noTrimData))
	if samePixels(compose(t, def, len(def.Frames)-1), compose(t, full, len(full.Frames)-1)) {
		t.Error("trimmed export leaked the trimmed-out final frame")
	}
	if !samePixels(compose(t, def, len(def.Frames)-1), compose(t, full, len(full.Frames)-2)) {
		t.Error("trimmed export final frame does not match screen before TrimOut")
	}
}

func TestExportSceneWithDedicatedTrim(t *testing.T) {
	t.Parallel()
	// scene demo: [200, 1000), trim: [300, 900), hidden inside trimmed scene: [500, 700)
	// t=100 "a" | 200 scene begin "b" | trim-in=300 | 400 "c" | 500..700 hidden "d" | 800 "e" | trim-out=900 | 900 "f" | 1000 scene end | 1100 "g" | exit 1200
	data := buildRecording(t, head.Head{Cols: 10, Rows: 2}, bin.WriterOptions{
		Meta: head.SetTrimMeta(nil, ms(300), ms(900)),
	}, func(w *bin.Writer, _ *bytes.Buffer) {
		out(t, w, 100, "a")
		span(t, w, 200, spanBegin(1, event.SpanScene, 0, "demo", event.SpanHints{}))
		out(t, w, 200, "b")
		out(t, w, 400, "c")
		span(t, w, 500, spanBegin(2, event.SpanHidden, 1, "", event.SpanHints{}))
		out(t, w, 600, "d")
		span(t, w, 700, spanEnd(2))
		out(t, w, 800, "e")
		out(t, w, 900, "f")
		span(t, w, 1000, spanEnd(1))
		out(t, w, 1100, "g")
		must(t, w.Exit(ms(1200), 0))
	})
	in := writeFile(t, "scene_trimmed.shot", data)

	// Kept frames: 300 "ab" (100ms), 400 "abc" (100ms), 700 "abcd" (100ms), 800 "abcde" (100ms + 2s hold = 2100ms).
	def, _ := exportSpans(t, in, "--scene", "demo")
	checkDelays(t, def, 100, 100, 100, 2100)

	// --show-hidden reveals hidden [500, 700) without un-trimming [200, 300) or [900, 1000).
	// Kept frames: 300 "ab" (100ms), 400 "abc" (200ms), 600 "abcd" (200ms), 800 "abcde" (100ms + 2s hold = 2100ms).
	shown, _ := exportSpans(t, in, "--scene", "demo", "--show-hidden")
	checkDelays(t, shown, 100, 200, 200, 2100)

	// Trim completely outside scene yields no frames.
	outsideData := buildRecording(t, head.Head{Cols: 10, Rows: 2}, bin.WriterOptions{
		Meta: head.SetTrimMeta(nil, 0, ms(150)),
	}, func(w *bin.Writer, _ *bytes.Buffer) {
		out(t, w, 100, "a")
		span(t, w, 200, spanBegin(1, event.SpanScene, 0, "demo", event.SpanHints{}))
		out(t, w, 400, "b")
		span(t, w, 800, spanEnd(1))
		must(t, w.Exit(ms(900), 0))
	})
	outsideIn := writeFile(t, "scene_trimmed_outside.shot", outsideData)
	outPath := filepath.Join(t.TempDir(), "out.png")
	code, stderr := runExportCmd(t, outsideIn, "-o", outPath, "--fps", spanFPS, "--keep-leading-blank", "--scene", "demo")
	if code == 0 || !strings.Contains(stderr, "no frames") {
		t.Errorf("export --scene demo (trim outside): exit %d, stderr %q, want no frames error", code, stderr)
	}
}
