package cli

import (
	"bytes"
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"

	"github.com/mikelorant/shellshot/internal/export/spanplan"
	"github.com/mikelorant/shellshot/internal/recording/bin"
	"github.com/mikelorant/shellshot/internal/recording/bin/event"
	"github.com/mikelorant/shellshot/internal/recording/bin/head"
	"github.com/mikelorant/shellshot/internal/replay"
)

// Replay shares the span plan of export, so these tests check what replay
// does with it: the waits it plans, the frames it draws and the text it shows.
// Every event sits on the 100ms grid of --fps 10, so the waits are plain sums.

// hiddenSceneRecording has a scene at 4x with a hidden span inside it. The
// hidden span types SECRET and erases it again, so the screen after the span
// is the screen before it.
//
//	t=100 "a"  200 scene begin (4x)  300 "b"  400 hidden begin  500 "SECRET"
//	600 erase  700 hidden end  1000 "c"  1200 scene end  1400 "d"  exit
func hiddenSceneRecording(t *testing.T) string {
	t.Helper()
	return spanRecording(t, func(w *bin.Writer) {
		out(t, w, 100, "a")
		span(t, w, 200, spanBegin(1, event.SpanScene, 0, "main", event.SpanHints{Speed: 4000}))
		out(t, w, 300, "b")
		span(t, w, 400, spanBegin(2, event.SpanHidden, 1, "", event.SpanHints{}))
		out(t, w, 500, "SECRET")
		out(t, w, 600, "\x1b[6D\x1b[K")
		span(t, w, 700, spanEnd(2))
		out(t, w, 1000, "c")
		span(t, w, 1200, spanEnd(1))
		out(t, w, 1400, "d")
		must(t, w.Exit(ms(1400), 0))
	})
}

// plannedWaits replays path with the given options on the 10 fps grid and
// returns the waits it asked for, the text of the frames drawn and the stats.
func plannedWaits(t *testing.T, path string, opts replay.Options, spans spanplan.Options) ([]time.Duration, string, string) {
	t.Helper()
	var waits []time.Duration
	if opts.Speed == 0 {
		opts.Speed = 1
	}
	opts.Sleep = func(_ context.Context, d time.Duration) error {
		waits = append(waits, d)
		return nil
	}
	var stdout, stderr bytes.Buffer
	cmd := &cobra.Command{}
	cmd.SetContext(t.Context())
	cmd.SetOut(&stdout)
	cmd.SetErr(&stderr)
	if err := runReplay(cmd, path, 10, opts, spans, true); err != nil {
		t.Fatalf("runReplay() error = %v", err)
	}
	return waits, stdout.String(), stderr.String()
}

// durations turns millisecond counts into durations.
func durations(n ...int) []time.Duration {
	var d []time.Duration
	for _, v := range n {
		d = append(d, ms(v))
	}
	return d
}

func TestReplayWaitsFollowHiddenSpansAndSceneHints(t *testing.T) {
	t.Parallel()
	path := hiddenSceneRecording(t)
	// The screens are blank, "a", "ab", "abc" and "abcd"; the last one has no
	// wait. "ab" is shown 300-400 and 700-1000 (the hidden 400-700 is cut).
	tests := []struct {
		name  string
		opts  replay.Options
		spans spanplan.Options
		want  []time.Duration
	}{
		// The scene runs at 4x from 200: "a" 100 + 100/4, "ab" 100/4 + 300/4,
		// "abc" 200/4 in the scene and 200 after it.
		{"hints and cut", replay.Options{}, spanplan.Options{}, durations(100, 125, 100, 250)},
		{"no hints", replay.Options{}, spanplan.Options{IgnoreHints: true}, durations(100, 200, 400, 400)},
		// --speed 2 replaces the hint and applies to the whole recording.
		{"speed flag", replay.Options{Speed: 2}, spanplan.Options{FlagSpeed: true}, durations(50, 100, 200, 200)},
		// The hidden screens play too: "ab", then "abSECRET" 500-600, then "ab".
		{"show hidden", replay.Options{}, spanplan.Options{ShowHidden: true}, durations(100, 125, 50, 25, 100, 250)},
		{"show hidden without hints", replay.Options{}, spanplan.Options{ShowHidden: true, IgnoreHints: true}, durations(100, 200, 200, 100, 400, 400)},
	}
	for _, tt := range tests {
		got, _, _ := plannedWaits(t, path, tt.opts, tt.spans)
		if !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%s: waits = %v, want %v", tt.name, got, tt.want)
		}
	}
}

// A recording without spans plays as it did before replay knew about them:
// the same waits and frames as playing its frames with no segments.
func TestReplayWithoutSpansIsUnchanged(t *testing.T) {
	t.Parallel()
	path := sceneHintRecording(t, event.SpanHints{}, false)
	opts := replay.Options{Speed: 2, IdleLimit: 300 * time.Millisecond, Clear: true, Color: true}

	want := func() ([]time.Duration, string) {
		it, _, closeAll, err := openFrames(path, 10, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer closeAll()
		var waits []time.Duration
		var stdout bytes.Buffer
		opts := opts
		opts.Sleep = func(_ context.Context, d time.Duration) error {
			waits = append(waits, d)
			return nil
		}
		if _, err := replay.PlayWithStats(t.Context(), it, &stdout, opts); err != nil {
			t.Fatal(err)
		}
		return waits, stdout.String()
	}
	wantWaits, wantOut := want()
	if len(wantWaits) == 0 {
		t.Fatal("the control replay waited never")
	}
	for _, spans := range []spanplan.Options{{}, {IgnoreHints: true}, {ShowHidden: true}, {IgnoreHints: true, ShowHidden: true}} {
		waits, stdout, _ := plannedWaits(t, path, opts, spans)
		if !reflect.DeepEqual(waits, wantWaits) || stdout != wantOut {
			t.Errorf("%+v: waits = %v, want %v; frames equal = %v", spans, waits, wantWaits, stdout == wantOut)
		}
	}
}

// The hidden text never reaches the output unless --show-hidden asks for it,
// and the cut costs no extra frame: the screen after the span is drawn as the
// next frame.
func TestReplayHidesHiddenText(t *testing.T) {
	t.Parallel()
	path := hiddenSceneRecording(t)
	run := func(args ...string) (stdout, stderr string) {
		t.Helper()
		code, stdout, stderr := runReplayCmd(t, append([]string{path, "--speed", "1000", "--fps", "10", "--clear", "--keep-leading-blank"}, args...)...)
		if code != 0 {
			t.Fatalf("replay %v: exit %d, stderr %q", args, code, stderr)
		}
		return stdout, stderr
	}

	cut, stderr := run()
	if strings.Contains(cut, "SECRET") {
		t.Errorf("default replay shows the hidden text: %q", cut)
	}
	// Five screens, one synchronized update each.
	if n := strings.Count(cut, frameStart); n != 5 {
		t.Errorf("default replay drew %d frames, want 5", n)
	}
	for _, want := range []string{"frames       5 shown (of 5)", "hidden       1 span cut, 0.3s"} {
		if !strings.Contains(stderr, want) {
			t.Errorf("summary lacks %q:\n%s", want, stderr)
		}
	}

	noHints, _ := run("--no-hints")
	if strings.Contains(noHints, "SECRET") {
		t.Errorf("--no-hints shows the hidden text: %q", noHints)
	}

	shown, stderr := run("--show-hidden")
	if !strings.Contains(shown, "SECRET") {
		t.Errorf("--show-hidden lacks the hidden text: %q", shown)
	}
	if n := strings.Count(shown, frameStart); n != 7 {
		t.Errorf("--show-hidden drew %d frames, want 7", n)
	}
	if strings.Contains(stderr, "hidden  ") {
		t.Errorf("--show-hidden summary reports a cut:\n%s", stderr)
	}
}

// --speed and --idle-limit given on the command line beat the scene hints;
// replay has no --hold.
func TestReplaySpanFlagOverrides(t *testing.T) {
	t.Parallel()
	tests := []struct {
		args []string
		want spanplan.Options
	}{
		{nil, spanplan.Options{}},
		{[]string{"--speed", "2"}, spanplan.Options{FlagSpeed: true}},
		{[]string{"--idle-limit", "1s"}, spanplan.Options{FlagIdleLimit: true}},
		{[]string{"--no-hints", "--show-hidden"}, spanplan.Options{}},
	}
	for _, tt := range tests {
		cmd := newReplayCmd()
		if err := cmd.ParseFlags(tt.args); err != nil {
			t.Fatal(err)
		}
		var got spanplan.Options
		setSpanFlagOverrides(cmd, &got)
		if got != tt.want {
			t.Errorf("%v: overrides = %+v, want %+v", tt.args, got, tt.want)
		}
	}
	if newReplayCmd().Flags().Lookup("hold") != nil {
		t.Error("replay has a --hold flag")
	}
}

func TestReplayTrailingHiddenDoesNotLeakFinalFrame(t *testing.T) {
	t.Parallel()
	path := trailingHiddenRecording(t)
	run := func(args ...string) string {
		t.Helper()
		code, stdout, stderr := runReplayCmd(t, append([]string{path, "--speed", "1000", "--fps", "10", "--clear", "--keep-leading-blank"}, args...)...)
		if code != 0 {
			t.Fatalf("replay %v: exit %d, stderr %q", args, code, stderr)
		}
		return stdout
	}

	cut := run()
	if strings.Contains(cut, "QUIT") {
		t.Errorf("default replay leaked trailing hidden text: %q", cut)
	}
	if n := strings.Count(cut, frameStart); n != 2 {
		t.Errorf("default replay drew %d frames, want 2", n)
	}

	shown := run("--show-hidden")
	if !strings.Contains(shown, "QUIT") {
		t.Errorf("--show-hidden replay lacks trailing hidden text: %q", shown)
	}
}

func TestReplaySceneFlag(t *testing.T) {
	t.Parallel()
	path := multiSceneRecording(t)
	run := func(args ...string) (string, string) {
		t.Helper()
		code, stdout, stderr := runReplayCmd(t, append([]string{path, "--fps", "10", "--clear", "--keep-leading-blank"}, args...)...)
		if code != 0 {
			t.Fatalf("replay %v: exit %d, stderr %q", args, code, stderr)
		}
		return stdout, stderr
	}

	out, stderr := run("--scene", "demo", "--speed", "1000")
	if strings.Contains(out, "SECRET") || strings.Contains(out, "abcdE") || strings.Contains(out, "abcdEf") {
		t.Errorf("--scene demo showed hidden or post-scene text: %q", out)
	}
	if n := strings.Count(out, frameStart); n != 3 {
		t.Errorf("--scene demo drew %d frames, want 3", n)
	}
	for _, want := range []string{"hidden       1 span cut, 0.3s", "0.8s recorded"} {
		if !strings.Contains(stderr, want) {
			t.Errorf("--scene demo summary lacks %q:\n%s", want, stderr)
		}
	}

	shown, shownErr := run("--scene", "demo", "--show-hidden", "--speed", "1000")
	if !strings.Contains(shown, "SECRET") {
		t.Errorf("--scene demo --show-hidden lacked hidden text: %q", shown)
	}
	if strings.Contains(shown, "abcdE") || strings.Contains(shown, "abcdEf") {
		t.Errorf("--scene demo --show-hidden leaked post-scene output: %q", shown)
	}
	if n := strings.Count(shown, frameStart); n != 5 {
		t.Errorf("--scene demo --show-hidden drew %d frames, want 5", n)
	}
	if strings.Contains(shownErr, "hidden  ") {
		t.Errorf("--scene demo --show-hidden summary reports a cut:\n%s", shownErr)
	}
	if !strings.Contains(shownErr, "0.8s recorded") {
		t.Errorf("--scene demo --show-hidden summary lacks scene duration:\n%s", shownErr)
	}

	// Without hints or hidden cuts, planned matches the scene duration (no saved note).
	_, plainErr := run("--scene", "demo", "--no-hints", "--show-hidden")
	if !strings.Contains(plainErr, "0.8s recorded") || strings.Contains(plainErr, "saved") || strings.Contains(plainErr, "hidden  ") {
		t.Errorf("--scene demo --no-hints --show-hidden summary unexpected:\n%s", plainErr)
	}

	code, _, stderr := runReplayCmd(t, path, "--scene", "nope")
	if code == 0 || !strings.Contains(stderr, "intro, demo, outro") {
		t.Errorf("replay --scene nope: exit %d, stderr %q, want available scene list", code, stderr)
	}

	code, _, stderr = runReplayCmd(t, path, "--scene", "")
	if code == 0 || !strings.Contains(stderr, "empty") {
		t.Errorf(`replay --scene "": exit %d, stderr %q, want empty scene error`, code, stderr)
	}
}

func TestReplaySceneWaits(t *testing.T) {
	t.Parallel()
	path := multiSceneRecording(t)
	// Final frame "abcd" stays on screen until demo ends at t=1400, so its
	// duration (200ms scaled) is included in the waits.
	tests := []struct {
		name  string
		opts  replay.Options
		spans spanplan.Options
		want  []time.Duration
	}{
		{"hints and cut", replay.Options{}, spanplan.Options{Scene: "demo"}, durations(50, 100, 100)},
		{"no hints", replay.Options{}, spanplan.Options{Scene: "demo", IgnoreHints: true}, durations(100, 200, 200)},
		{"no hints and show hidden", replay.Options{}, spanplan.Options{Scene: "demo", IgnoreHints: true, ShowHidden: true}, durations(100, 200, 100, 200, 200)},
		{"speed flag overrides hint", replay.Options{Speed: 4}, spanplan.Options{Scene: "demo", FlagSpeed: true}, durations(25, 50, 50)},
	}
	for _, tt := range tests {
		got, _, _ := plannedWaits(t, path, tt.opts, tt.spans)
		if !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%s: waits = %v, want %v", tt.name, got, tt.want)
		}
	}
}

func trimmedSpanRecording(t *testing.T) string {
	t.Helper()
	// t=100 "a" | trim-in=200 | 300 "b" | 400..700 hidden "SECRET"+erase | 800 "c" | trim-out=900 | 1000 "TAIL" | exit 1100
	data := buildRecording(t, head.Head{Cols: 10, Rows: 2}, bin.WriterOptions{
		Meta: head.SetTrimMeta(nil, ms(200), ms(900)),
	}, func(w *bin.Writer, _ *bytes.Buffer) {
		out(t, w, 100, "a")
		out(t, w, 300, "b")
		span(t, w, 400, spanBegin(1, event.SpanHidden, 0, "", event.SpanHints{}))
		out(t, w, 500, "SECRET")
		out(t, w, 600, "\x1b[6D\x1b[K")
		span(t, w, 700, spanEnd(1))
		out(t, w, 800, "c")
		out(t, w, 1000, "TAIL")
		must(t, w.Exit(ms(1100), 0))
	})
	return writeFile(t, "trimmed.shot", data)
}

func TestReplayRespectsDedicatedTrimMetadata(t *testing.T) {
	t.Parallel()
	path := trimmedSpanRecording(t)
	run := func(args ...string) string {
		t.Helper()
		code, stdout, stderr := runReplayCmd(t, append([]string{path, "--speed", "1000", "--fps", "10", "--clear", "--keep-leading-blank"}, args...)...)
		if code != 0 {
			t.Fatalf("replay %v: exit %d, stderr %q", args, code, stderr)
		}
		return stdout
	}

	def := run()
	if strings.Contains(def, "SECRET") || strings.Contains(def, "TAIL") {
		t.Errorf("default trimmed replay leaked hidden or tail text: %q", def)
	}
	if !strings.Contains(def, "a") || !strings.Contains(def, "b") || !strings.Contains(def, "c") {
		t.Errorf("default trimmed replay missing kept text: %q", def)
	}

	// --show-hidden reveals SECRET but must NOT un-trim TAIL.
	shown := run("--show-hidden")
	if !strings.Contains(shown, "SECRET") {
		t.Errorf("--show-hidden lacks hidden span text: %q", shown)
	}
	if strings.Contains(shown, "TAIL") {
		t.Errorf("--show-hidden leaked trimmed-out TAIL text: %q", shown)
	}

	// Even with --no-hints --show-hidden, dedicated trim stays active.
	both := run("--no-hints", "--show-hidden")
	if !strings.Contains(both, "SECRET") {
		t.Errorf("--no-hints --show-hidden lacks hidden span text: %q", both)
	}
	if strings.Contains(both, "TAIL") {
		t.Errorf("--no-hints --show-hidden leaked trimmed-out TAIL text: %q", both)
	}

	// Wait timing skips [0, 200ms) and [900ms, end]:
	// kept frames: 200ms "a" (100ms), 300ms "ab" (100ms+300ms hidden cut=100+100=200ms), 800ms "abc" (100ms to 900ms).
	waits, _, _ := plannedWaits(t, path, replay.Options{}, spanplan.Options{})
	if want := durations(100, 200, 100); !reflect.DeepEqual(waits, want) {
		t.Errorf("trimmed waits = %v, want %v", waits, want)
	}
}

func TestReplaySceneWithDedicatedTrim(t *testing.T) {
	t.Parallel()
	runSummary := func(path string, args ...string) (string, string) {
		t.Helper()
		code, stdout, stderr := runReplayCmd(t, append([]string{path, "--speed", "1000", "--fps", "10", "--clear", "--keep-leading-blank"}, args...)...)
		if code != 0 {
			t.Fatalf("replay %v: exit %d, stderr %q", args, code, stderr)
		}
		return stdout, stderr
	}

	t.Run("trim clips scene without hidden spans", func(t *testing.T) {
		t.Parallel()
		// scene demo: [200, 800), no hidden spans, trim: [300, 700) -> 0.4s recorded, no hidden cuts.
		data := buildRecording(t, head.Head{Cols: 10, Rows: 2}, bin.WriterOptions{
			Meta: head.SetTrimMeta(nil, ms(300), ms(700)),
		}, func(w *bin.Writer, _ *bytes.Buffer) {
			out(t, w, 100, "a")
			span(t, w, 200, spanBegin(1, event.SpanScene, 0, "demo", event.SpanHints{}))
			out(t, w, 400, "b")
			out(t, w, 600, "c")
			out(t, w, 700, "Z")
			span(t, w, 800, spanEnd(1))
			must(t, w.Exit(ms(900), 0))
		})
		path := writeFile(t, "scene_trim_clip.shot", data)

		out, stderr := runSummary(path, "--scene", "demo")
		if strings.Contains(out, "Z") {
			t.Errorf("clipped scene leaked trimmed-out frame Z: %q", out)
		}
		if !strings.Contains(stderr, "0.4s recorded") {
			t.Errorf("summary lacks trimmed duration 0.4s recorded:\n%s", stderr)
		}
		if strings.Contains(stderr, "hidden  ") {
			t.Errorf("summary counted trim skips as hidden cuts:\n%s", stderr)
		}
		waits, _, _ := plannedWaits(t, path, replay.Options{}, spanplan.Options{Scene: "demo"})
		if want := durations(100, 200, 100); !reflect.DeepEqual(waits, want) {
			t.Errorf("waits = %v, want %v", waits, want)
		}
	})

	t.Run("trim clips scene with inner hidden span", func(t *testing.T) {
		t.Parallel()
		// scene demo: [200, 1000), trim: [300, 900) -> 0.6s recorded; hidden [500, 700) -> 1 span cut, 0.2s.
		data := buildRecording(t, head.Head{Cols: 10, Rows: 2}, bin.WriterOptions{
			Meta: head.SetTrimMeta(nil, ms(300), ms(900)),
		}, func(w *bin.Writer, _ *bytes.Buffer) {
			out(t, w, 100, "a")
			span(t, w, 200, spanBegin(1, event.SpanScene, 0, "demo", event.SpanHints{}))
			out(t, w, 400, "b")
			span(t, w, 500, spanBegin(2, event.SpanHidden, 1, "", event.SpanHints{}))
			out(t, w, 550, "SECRET")
			out(t, w, 650, "\x1b[6D\x1b[K")
			span(t, w, 700, spanEnd(2))
			out(t, w, 800, "c")
			out(t, w, 900, "Z")
			span(t, w, 1000, spanEnd(1))
			must(t, w.Exit(ms(1100), 0))
		})
		path := writeFile(t, "scene_trim_hidden.shot", data)

		out, stderr := runSummary(path, "--scene", "demo")
		if strings.Contains(out, "SECRET") || strings.Contains(out, "Z") {
			t.Errorf("clipped scene leaked hidden or trimmed-out text: %q", out)
		}
		for _, want := range []string{"0.6s recorded", "hidden       1 span cut, 0.2s"} {
			if !strings.Contains(stderr, want) {
				t.Errorf("summary lacks %q:\n%s", want, stderr)
			}
		}
	})

	t.Run("trim overlapping hidden span inside scene counts only trimmed overlap", func(t *testing.T) {
		t.Parallel()
		// scene demo: [200, 800), hidden: [400, 600), trim: [500, 700) -> 0.2s recorded, 1 span cut, 0.1s.
		data := buildRecording(t, head.Head{Cols: 10, Rows: 2}, bin.WriterOptions{
			Meta: head.SetTrimMeta(nil, ms(500), ms(700)),
		}, func(w *bin.Writer, _ *bytes.Buffer) {
			out(t, w, 100, "a")
			span(t, w, 200, spanBegin(1, event.SpanScene, 0, "demo", event.SpanHints{}))
			out(t, w, 300, "b")
			span(t, w, 400, spanBegin(2, event.SpanHidden, 1, "", event.SpanHints{}))
			out(t, w, 500, "SECRET")
			span(t, w, 600, spanEnd(2))
			out(t, w, 650, "c")
			span(t, w, 800, spanEnd(1))
			must(t, w.Exit(ms(900), 0))
		})
		path := writeFile(t, "scene_trim_overlap.shot", data)

		_, stderr := runSummary(path, "--scene", "demo")
		for _, want := range []string{"0.2s recorded", "hidden       1 span cut, 0.1s"} {
			if !strings.Contains(stderr, want) {
				t.Errorf("summary lacks %q:\n%s", want, stderr)
			}
		}
	})

	t.Run("trim completely outside scene reports empty playback and zero cuts", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			name    string
			trimIn  time.Duration
			trimOut time.Duration
		}{
			{name: "trim before scene", trimOut: ms(100)},
			{name: "trim after scene", trimIn: ms(900)},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				data := buildRecording(t, head.Head{Cols: 10, Rows: 2}, bin.WriterOptions{
					Meta: head.SetTrimMeta(nil, tc.trimIn, tc.trimOut),
				}, func(w *bin.Writer, _ *bytes.Buffer) {
					out(t, w, 100, "a")
					span(t, w, 200, spanBegin(1, event.SpanScene, 0, "demo", event.SpanHints{}))
					out(t, w, 400, "b")
					span(t, w, 800, spanEnd(1))
					out(t, w, 1000, "c")
					must(t, w.Exit(ms(1100), 0))
				})
				path := writeFile(t, "scene_trim_outside.shot", data)

				out, stderr := runSummary(path, "--scene", "demo")
				if out != "" {
					t.Errorf("expected empty output, got %q", out)
				}
				for _, want := range []string{"0 shown (of 0)", "0.0s recorded"} {
					if !strings.Contains(stderr, want) {
						t.Errorf("summary lacks %q:\n%s", want, stderr)
					}
				}
				if strings.Contains(stderr, "hidden  ") {
					t.Errorf("summary counted trimmed-out scene as hidden cut:\n%s", stderr)
				}
			})
		}
	})
}
