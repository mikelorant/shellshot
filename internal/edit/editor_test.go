package edit

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"io"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mikelorant/shellshot/internal/recording/bin"
	"github.com/mikelorant/shellshot/internal/recording/bin/event"
	"github.com/mikelorant/shellshot/internal/recording/bin/head"
	"github.com/mikelorant/shellshot/internal/snapshot"
)

func mustWriteEditorFixture(t *testing.T) string {
	t.Helper()
	return writeTestRecording(t, "demo.shot",
		head.Head{Cols: 40, Rows: 10},
		bin.WriterOptions{CoalesceTicks: 0},
		0o600,
		func(w *bin.Writer) {
			_ = w.Span(0, event.Span{Op: event.SpanBegin, ID: 1, Type: event.SpanScene, Name: "setup"})
			_ = w.WriteEvent(0, event.KindOut, []byte("hello world\r\n"))
			_ = w.WriteEvent(2*time.Second, event.KindOut, []byte("step 1\r\n"))
			_ = w.Span(4*time.Second, event.Span{Op: event.SpanEnd, ID: 1})
			_ = w.Span(4*time.Second, event.Span{Op: event.SpanBegin, ID: 2, Type: event.SpanScene, Name: "run"})
			_ = w.WriteEvent(6*time.Second, event.KindOut, []byte("secret token\r\n"))
			_ = w.Span(10*time.Second, event.Span{Op: event.SpanEnd, ID: 2})
			_ = w.WriteEvent(10*time.Second, event.KindExit, []byte{0})
		},
	)
}

func newTestEditor(t *testing.T, opts Options) (*Editor, *Index) {
	t.Helper()
	if opts.SrcPath == "" {
		opts.SrcPath = mustWriteEditorFixture(t)
	}
	if opts.FPS <= 0 {
		opts.FPS = 10
	}
	idx, err := LoadIndex(opts.SrcPath, opts.FPS)
	if err != nil {
		t.Fatalf("LoadIndex: %v", err)
	}
	ed := NewEditor(idx, opts)
	ed.Resize(120, 36, CellPixels{W: 9, H: 18})
	_ = ed.Render()
	return ed, idx
}

func findHit(t *testing.T, ed *Editor, match func(HitRegion) bool) HitRegion {
	t.Helper()
	for _, r := range ed.hitRegions {
		if match(r) {
			return r
		}
	}
	t.Fatalf("hit region not found among %d regions", len(ed.hitRegions))
	return HitRegion{}
}

func TestEditorPlaybackNavigationAndOptions(t *testing.T) {
	t.Parallel()
	ed, _ := newTestEditor(t, Options{FPS: 10})

	// Space toggles playback.
	ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyRune, Rune: ' '})
	if !ed.Playing() {
		t.Fatal("expected Playing after Space")
	}
	ed.Tick(500 * time.Millisecond)
	if ed.Playhead() != 500*time.Millisecond {
		t.Fatalf("Playhead after tick = %v, want 500ms", ed.Playhead())
	}

	// Step forward/back pauses playback and moves 1/fps (100ms).
	ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyRune, Rune: '.'})
	if ed.Playing() || ed.Playhead() != 600*time.Millisecond {
		t.Fatalf("after '.': playing=%v playhead=%v, want false/600ms", ed.Playing(), ed.Playhead())
	}
	ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyRune, Rune: ','})
	if ed.Playhead() != 500*time.Millisecond {
		t.Fatalf("after ',': playhead=%v, want 500ms", ed.Playhead())
	}

	// Scrub Left/Right (+/-250ms, Shift +/-1s).
	ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyRight})
	if ed.Playhead() != 750*time.Millisecond {
		t.Fatalf("after Right: playhead=%v, want 750ms", ed.Playhead())
	}
	ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyRight, Shift: true})
	if ed.Playhead() != 1750*time.Millisecond {
		t.Fatalf("after Shift+Right: playhead=%v, want 1.75s", ed.Playhead())
	}
	ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyLeft})
	if ed.Playhead() != 1500*time.Millisecond {
		t.Fatalf("after Left: playhead=%v, want 1.5s", ed.Playhead())
	}

	// Boundary jumps n/p.
	ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyRune, Rune: 'n'})
	if ed.Playhead() != 4*time.Second {
		t.Fatalf("after 'n': playhead=%v, want 4s", ed.Playhead())
	}
	ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyRune, Rune: 'p'})
	if ed.Playhead() != 0 {
		t.Fatalf("after 'p': playhead=%v, want 0", ed.Playhead())
	}

	// Speed cycle, loop, show-hidden.
	for _, want := range []float64{2.0, 4.0, 0.5, 1.0} {
		ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyRune, Rune: 's'})
		if ed.Speed() != want {
			t.Fatalf("speed = %v, want %v", ed.Speed(), want)
		}
	}
	ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyRune, Rune: 'o'})
	if !ed.Loop() {
		t.Fatal("expected loop enabled")
	}
	ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyRune, Rune: 'v'})
	if !ed.ShowHidden() {
		t.Fatal("expected showHidden enabled")
	}

	// Loop wraps back to Trim.In when playback reaches Trim.Out.
	ed.setPlayhead(9950*time.Millisecond, false)
	ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyRune, Rune: ' '})
	ed.Tick(100 * time.Millisecond)
	if !ed.Playing() || ed.Playhead() != 0 {
		t.Fatalf("loop wrap: playing=%v playhead=%v, want true/0", ed.Playing(), ed.Playhead())
	}
}

func TestEditorTrimUndoRedoAndDirty(t *testing.T) {
	t.Parallel()
	ed, _ := newTestEditor(t, Options{FPS: 10})

	// Move to 2s and set Trim In with '['.
	ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyRight, Shift: true})
	ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyRight, Shift: true})
	ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyRune, Rune: '['})
	if ed.Doc().Trim.In != 2*time.Second || !ed.Dirty() {
		t.Fatalf("Trim.In=%v dirty=%v, want 2s/true", ed.Doc().Trim.In, ed.Dirty())
	}

	// Move to 8s and set Trim Out with ']'.
	ed.setPlayhead(8*time.Second, false)
	ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyRune, Rune: ']'})
	if ed.Doc().Trim.Out != 8*time.Second {
		t.Fatalf("Trim.Out=%v, want 8s", ed.Doc().Trim.Out)
	}

	// Home/End jump to Trim In / Trim Out.
	ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyHome})
	if ed.Playhead() != 2*time.Second {
		t.Fatalf("Home playhead=%v, want 2s", ed.Playhead())
	}
	ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyEnd})
	if ed.Playhead() != 8*time.Second {
		t.Fatalf("End playhead=%v, want 8s", ed.Playhead())
	}

	// Clear Trim In/Out with '{' / '}'.
	ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyRune, Rune: '{'})
	if ed.Doc().Trim.In != 0 {
		t.Fatalf("after '{': Trim.In=%v, want 0", ed.Doc().Trim.In)
	}
	ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyRune, Rune: '}'})
	if ed.Doc().Trim.Out != 0 {
		t.Fatalf("after '}': Trim.Out=%v, want 0", ed.Doc().Trim.Out)
	}

	// Undo all 4 edits -> document returns clean.
	for range 4 {
		ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyCtrlZ})
	}
	if ed.Dirty() {
		t.Fatalf("expected clean doc after undoing all edits, rev=%d saved=%d", ed.Doc().Rev, ed.Doc().SavedRev)
	}

	// Redo re-applies Trim.In=2s and marks dirty.
	ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyCtrlY})
	if ed.Doc().Trim.In != 2*time.Second || !ed.Dirty() {
		t.Fatalf("after redo: Trim.In=%v dirty=%v, want 2s/true", ed.Doc().Trim.In, ed.Dirty())
	}
}

func TestEditorHideUnhideSplitAndRename(t *testing.T) {
	t.Parallel()
	ed, _ := newTestEditor(t, Options{FPS: 10})

	// Mark selection [1s, 3s] and hide it.
	ed.setPlayhead(1*time.Second, false)
	ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyRune, Rune: 'm'})
	ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyRight, Shift: true})
	ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyRight, Shift: true})
	ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyRune, Rune: 'h'})

	var hiddenIdx = -1
	for i, s := range ed.Doc().Spans {
		if s.Type == event.SpanHidden {
			hiddenIdx = i
			if s.Start != 1*time.Second || s.End != 3*time.Second {
				t.Fatalf("hidden span range = [%v, %v], want [1s, 3s]", s.Start, s.End)
			}
		}
	}
	if hiddenIdx == -1 {
		t.Fatal("expected hidden span to be created")
	}

	// Select hidden span and unhide via 'u'.
	ed.selectSpan(hiddenIdx, true)
	ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyRune, Rune: 'u'})
	for _, s := range ed.Doc().Spans {
		if s.Type == event.SpanHidden {
			t.Fatalf("expected hidden span removed, still found %+v", s)
		}
	}

	// Split scene "setup" [0, 4s] at 2s.
	ed.setPlayhead(2*time.Second, false)
	ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyRune, Rune: 'x'})
	if len(ed.Doc().Spans) != 3 {
		t.Fatalf("after split: len(Spans)=%d, want 3", len(ed.Doc().Spans))
	}

	// Inline rename first span.
	ed.selectSpan(0, false)
	ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyRune, Rune: 'r'})
	for range 10 {
		ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyBackspace})
	}
	for _, ch := range "intro" {
		ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyRune, Rune: ch})
	}
	ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyEnter})
	if ed.Doc().Spans[0].Name != "intro" {
		t.Fatalf("renamed span = %q, want %q", ed.Doc().Spans[0].Name, "intro")
	}
}

func TestEditorMouseDragSelectButtonsAndWheelZoom(t *testing.T) {
	t.Parallel()
	ed, _ := newTestEditor(t, Options{FPS: 10})

	track := ed.Layout().Track
	if track.Empty() {
		t.Fatal("expected non-empty track")
	}

	// Move playhead away from Trim.In (playhead has higher hit priority when overlapping).
	ed.setPlayhead(5*time.Second, false)
	_ = ed.Render()

	// Drag Trim In handle across several cells -> single coalesced undo entry.
	inHit := findHit(t, ed, func(r HitRegion) bool { return r.Kind == HitTrimIn })
	ed.HandleMouse(MouseEvent{X: inHit.Rect.X, Y: inHit.Rect.Y, Button: MouseButtonLeft, Action: MousePress})
	ed.HandleMouse(MouseEvent{X: track.X + track.W/6, Y: track.Y, Button: MouseButtonLeft, Action: MouseDrag})
	ed.HandleMouse(MouseEvent{X: track.X + track.W/4, Y: track.Y, Button: MouseButtonLeft, Action: MouseDrag})
	ed.HandleMouse(MouseEvent{X: track.X + track.W/4, Y: track.Y, Button: MouseButtonLeft, Action: MouseRelease})
	if ed.Doc().Trim.In <= 0 {
		t.Fatalf("expected Trim.In > 0 after handle drag, got %v", ed.Doc().Trim.In)
	}
	if ed.History().UndoLen() != 1 {
		t.Fatalf("UndoLen = %d, want 1 coalesced entry", ed.History().UndoLen())
	}

	// Re-render to refresh hit regions, then drag on track body to create selection.
	_ = ed.Render()
	startX := track.X + track.W/2
	endX := track.X + (track.W*3)/4
	ed.HandleMouse(MouseEvent{X: startX, Y: track.Y, Button: MouseButtonLeft, Action: MousePress})
	ed.HandleMouse(MouseEvent{X: endX, Y: track.Y, Button: MouseButtonLeft, Action: MouseDrag})
	ed.HandleMouse(MouseEvent{X: endX, Y: track.Y, Button: MouseButtonLeft, Action: MouseRelease})
	if !ed.Selection().HasSel {
		t.Fatal("expected selection active after track drag")
	}

	// Click Hide button.
	_ = ed.Render()
	hideBtn := findHit(t, ed, func(r HitRegion) bool { return r.Kind == HitButton && r.Button == BtnHideSel })
	ed.HandleMouse(MouseEvent{X: hideBtn.Rect.X, Y: hideBtn.Rect.Y, Button: MouseButtonLeft, Action: MousePress})
	if ed.Selection().HasSel {
		t.Fatal("expected selection cleared after clicking Hide sel")
	}

	// Click Split button to split the span at the playhead.
	spanCountBefore := len(ed.Doc().Spans)
	ed.setPlayhead(1*time.Second, false)
	_ = ed.Render()
	splitBtn := findHit(t, ed, func(r HitRegion) bool { return r.Kind == HitButton && r.Button == BtnSplit })
	ed.HandleMouse(MouseEvent{X: splitBtn.Rect.X, Y: splitBtn.Rect.Y, Button: MouseButtonLeft, Action: MousePress})
	if len(ed.Doc().Spans) != spanCountBefore+1 {
		t.Fatalf("len(Spans) = %d after clicking Split, want %d", len(ed.Doc().Spans), spanCountBefore+1)
	}

	// Click Play button.
	playBtn := findHit(t, ed, func(r HitRegion) bool { return r.Kind == HitButton && r.Button == BtnPlay })
	ed.HandleMouse(MouseEvent{X: playBtn.Rect.X, Y: playBtn.Rect.Y, Button: MouseButtonLeft, Action: MousePress})
	if !ed.Playing() {
		t.Fatal("expected Playing after clicking Play button")
	}

	// Mouse wheel over timeline zooms in/out.
	ed.HandleMouse(MouseEvent{X: track.X + track.W/2, Y: track.Y, Button: MouseButtonWheelUp, Action: MouseWheelUp})
	if ed.Zoom() <= 1.0 {
		t.Fatalf("expected Zoom > 1 after wheel up, got %v", ed.Zoom())
	}
	ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyRune, Rune: '0'})
	if ed.Zoom() != 1.0 {
		t.Fatalf("expected Zoom reset to 1, got %v", ed.Zoom())
	}
}

func TestEditorQuitPromptHelpResizeAndSaveRoundTrip(t *testing.T) {
	t.Parallel()
	src := mustWriteEditorFixture(t)
	out := filepath.Join(t.TempDir(), "edited.shot")
	ed, _ := newTestEditor(t, Options{SrcPath: src, OutPath: out, FPS: 10})

	// Help modal toggles open/closed and hides/restores Kitty placement.
	ed.SetGraphicsMode(GraphicsKitty, false)
	img := image.NewRGBA(image.Rect(0, 0, 20, 20))
	ed.lastSeq = 1
	ed.HandleRenderResult(RenderResult{Seq: 1, At: 0, Img: img})
	firstFrame := ed.Render()
	if !strings.Contains(firstFrame, "\x1b_G") {
		t.Fatal("expected Kitty APC frame output in Kitty mode")
	}
	ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyRune, Rune: '?'})
	if !ed.HelpOpen() {
		t.Fatal("expected help modal open")
	}
	helpFrame := ed.Render()
	if !strings.Contains(helpFrame, "a=d") {
		t.Fatal("expected active Kitty placement to hide when help modal opens")
	}
	ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyEsc})
	if ed.HelpOpen() {
		t.Fatal("expected help modal closed after Esc")
	}

	// Compact resize & too-small resize.
	ed.Resize(80, 24, CellPixels{W: 9, H: 18})
	if ed.Layout().Mode != LayoutCompact {
		t.Fatalf("expected LayoutCompact at 80x24, got %v", ed.Layout().Mode)
	}
	ed.Resize(40, 12, CellPixels{W: 9, H: 18})
	if ed.Layout().Mode != LayoutTooSmall {
		t.Fatalf("expected LayoutTooSmall at 40x12, got %v", ed.Layout().Mode)
	}
	if !strings.Contains(ed.Render(), "too small") {
		t.Fatal("expected too-small warning")
	}
	ed.Resize(120, 36, CellPixels{W: 9, H: 18})

	// Edit -> dirty quit prompt cancel -> quit save & round-trip load.
	ed.setPlayhead(1*time.Second, false)
	ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyRune, Rune: '['})
	ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyRune, Rune: 'q'})
	if !ed.QuitPromptOpen() || ed.QuitRequested() {
		t.Fatal("expected dirty quit prompt instead of immediate quit")
	}
	ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyRune, Rune: 'c'})
	if ed.QuitPromptOpen() || ed.QuitRequested() {
		t.Fatal("expected quit prompt cancelled by 'c'")
	}

	// Save & quit via 's'.
	ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyRune, Rune: 'q'})
	ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyRune, Rune: 's'})
	if !ed.QuitRequested() || ed.Dirty() {
		t.Fatalf("after save&quit: quit=%v dirty=%v, want true/false", ed.QuitRequested(), ed.Dirty())
	}

	reopened, err := LoadIndex(out, 10)
	if err != nil {
		t.Fatalf("LoadIndex(out): %v", err)
	}
	if reopened.Doc.Trim.In != 1*time.Second {
		t.Fatalf("reopened Trim.In = %v, want 1s", reopened.Doc.Trim.In)
	}
}

func TestEditorRunTerminalLifecycle(t *testing.T) {
	t.Parallel()
	src := mustWriteEditorFixture(t)
	var out bytes.Buffer
	in := strings.NewReader("q")

	err := Run(context.Background(), in, &out, func() (int, int, CellPixels, error) {
		return 100, 30, CellPixels{W: 9, H: 18}, nil
	}, Options{
		SrcPath:  src,
		Graphics: GraphicsText,
		FPS:      10,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	got := out.String()
	for _, seq := range []string{enterAltScreen, hideCursor, enableMouse, disableMouse, showCursor, leaveAltScreen} {
		if !strings.Contains(got, seq) {
			t.Errorf("Run output missing terminal lifecycle sequence %q", seq)
		}
	}
	if strings.Contains(got, "\x1b_G") {
		t.Errorf("Run in text mode emitted Kitty graphics sequence")
	}
}

func TestEditorRenderWorkerIntegration(t *testing.T) {
	t.Parallel()
	src := mustWriteEditorFixture(t)
	ed, _ := newTestEditor(t, Options{SrcPath: src, Graphics: GraphicsKitty, FPS: 10})

	worker := NewRenderWorker(func(_ context.Context, _ snapshot.Snapshot) (*image.RGBA, error) {
		return image.NewRGBA(image.Rect(0, 0, 16, 16)), nil
	})
	defer worker.Close()

	ed.SetRenderWorker(worker)
	select {
	case res := <-worker.Results():
		ed.HandleRenderResult(res)
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for fake render worker result")
	}
	frame := ed.Render()
	if !strings.Contains(frame, "\x1b_G") {
		t.Fatal("expected Kitty APC sequence after worker result")
	}
}

func TestEditorHalfBlockModeAndWorkerIntegration(t *testing.T) {
	t.Parallel()
	src := mustWriteEditorFixture(t)
	ed, _ := newTestEditor(t, Options{SrcPath: src, Graphics: GraphicsHalfBlock, FPS: 10})

	if got := ed.ViewState().GraphicsMode; got != "halfblock" {
		t.Fatalf("ViewState().GraphicsMode = %q, want halfblock", got)
	}

	worker := NewRenderWorker(func(_ context.Context, _ snapshot.Snapshot) (*image.RGBA, error) {
		img := image.NewRGBA(image.Rect(0, 0, 20, 20))
		for y := 0; y < 20; y++ {
			c := color.RGBA{R: 255, G: 0, B: 0, A: 255}
			if y >= 10 {
				c = color.RGBA{R: 0, G: 255, B: 0, A: 255}
			}
			for x := 0; x < 20; x++ {
				img.SetRGBA(x, y, c)
			}
		}
		return img, nil
	})
	defer worker.Close()

	ed.SetRenderWorker(worker)
	select {
	case res := <-worker.Results():
		ed.HandleRenderResult(res)
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for half-block render worker result")
	}

	frame := ed.Render()
	if strings.Contains(frame, "\x1b_G") {
		t.Fatal("halfblock mode emitted Kitty APC sequence")
	}
	if !strings.Contains(frame, "▀") || !strings.Contains(frame, "\x1b[38;2;") {
		t.Fatal("expected truecolor half-block preview output after worker result")
	}

	// Opening and closing help modal never emits Kitty delete APC and restores preview.
	ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyRune, Rune: '?'})
	helpFrame := ed.Render()
	if strings.Contains(helpFrame, "\x1b_G") {
		t.Fatal("halfblock mode emitted Kitty APC delete when help modal opened")
	}
	ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyEsc})
	restored := ed.Render()
	if !strings.Contains(restored, "▀") {
		t.Fatal("expected half-block preview to redraw after closing help modal")
	}

	// Run lifecycle in explicit halfblock mode must never emit Kitty APC (no ClearAll).
	var out bytes.Buffer
	err := Run(context.Background(), strings.NewReader("q"), &out, func() (int, int, CellPixels, error) {
		return 100, 30, CellPixels{W: 9, H: 18}, nil
	}, Options{
		SrcPath:  src,
		Graphics: GraphicsHalfBlock,
		FPS:      10,
	})
	if err != nil {
		t.Fatalf("Run(halfblock): %v", err)
	}
	if strings.Contains(out.String(), "\x1b_G") {
		t.Fatal("Run in halfblock mode emitted Kitty APC sequence")
	}
	if strings.Contains(out.String(), "HALFBLOCK") || strings.Contains(out.String(), "halfblock") {
		t.Fatal("Run in halfblock mode must not display protocol label in chrome")
	}
}

func TestEditorAutoFallbackFromColorterm(t *testing.T) {
	src := mustWriteEditorFixture(t)
	// Clear Kitty hints so auto mode exercises the fallback branch.
	for _, k := range []string{"KITTY_WINDOW_ID", "GHOSTTY_RESOURCES_DIR", "WEZTERM_EXECUTABLE", "TMUX", "TERM_PROGRAM"} {
		t.Setenv(k, "")
	}
	t.Setenv("TERM", "xterm-256color")

	t.Run("no truecolor falls back to text", func(t *testing.T) {
		t.Setenv("COLORTERM", "")
		var out bytes.Buffer
		err := Run(context.Background(), strings.NewReader("q"), &out, func() (int, int, CellPixels, error) {
			return 100, 30, CellPixels{W: 9, H: 18}, nil
		}, Options{SrcPath: src, Graphics: GraphicsAuto, FPS: 10})
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
		got := out.String()
		if strings.Contains(got, "\x1b_G") {
			t.Fatal("auto text fallback emitted Kitty APC sequence")
		}
		if strings.Contains(got, "▀") {
			t.Fatal("expected auto fallback without COLORTERM not to emit halfblock pixels")
		}
	})

	t.Run("truecolor also falls back to text", func(t *testing.T) {
		t.Setenv("COLORTERM", "truecolor")
		var out bytes.Buffer
		err := Run(context.Background(), strings.NewReader("q"), &out, func() (int, int, CellPixels, error) {
			return 100, 30, CellPixels{W: 9, H: 18}, nil
		}, Options{SrcPath: src, Graphics: GraphicsAuto, FPS: 10})
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
		got := out.String()
		if strings.Contains(got, "\x1b_G") {
			t.Fatal("auto text fallback emitted Kitty APC sequence")
		}
		if strings.Contains(got, "▀") {
			t.Fatal("expected auto fallback with COLORTERM=truecolor not to emit halfblock pixels")
		}
	})
}

func TestEditorTrimAtPlayheadEnforcesNonEmptyGap(t *testing.T) {
	t.Parallel()
	ed, _ := newTestEditor(t, Options{FPS: 10}) // frameDuration = 100ms

	// Set Trim.In=2s, Trim.Out=5s.
	ed.setPlayhead(2*time.Second, false)
	ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyRune, Rune: '['})
	ed.setPlayhead(5*time.Second, false)
	ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyRune, Rune: ']'})

	// Attempt Trim.In at or past Trim.Out -> rejected without mutating Trim.
	ed.setPlayhead(5*time.Second, false)
	ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyRune, Rune: '['})
	if ed.Doc().Trim.In != 2*time.Second || ed.Doc().Trim.Out != 5*time.Second {
		t.Fatalf("Trim mutated on '[' at Trim.Out: got %+v, want {2s 5s}", ed.Doc().Trim)
	}

	// Attempt Trim.In inside minGap of Trim.Out -> clamped to Trim.Out - 100ms.
	ed.setPlayhead(4950*time.Millisecond, false)
	ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyRune, Rune: '['})
	if want := 4900 * time.Millisecond; ed.Doc().Trim.In != want {
		t.Fatalf("Trim.In = %v, want %v", ed.Doc().Trim.In, want)
	}

	// Attempt Trim.Out at or before Trim.In -> rejected without mutating Trim.
	ed.setPlayhead(4900*time.Millisecond, false)
	ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyRune, Rune: ']'})
	if ed.Doc().Trim.Out != 5*time.Second {
		t.Fatalf("Trim.Out mutated on ']' at Trim.In: got %v, want 5s", ed.Doc().Trim.Out)
	}
	ed.setPlayhead(1*time.Second, false)
	ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyRune, Rune: ']'})
	if ed.Doc().Trim.Out != 5*time.Second {
		t.Fatalf("Trim.Out mutated on ']' before Trim.In: got %v, want 5s", ed.Doc().Trim.Out)
	}

	// Attempt Trim.Out inside minGap of Trim.In -> clamped to Trim.In + 100ms.
	ed.setPlayhead(4950*time.Millisecond, false)
	ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyRune, Rune: ']'})
	if want := 5 * time.Second; ed.Doc().Trim.Out != want {
		t.Fatalf("Trim.Out = %v, want %v", ed.Doc().Trim.Out, want)
	}

	// Trim.Out at recording duration clears Out to 0.
	ed.setPlayhead(ed.Doc().Duration, false)
	ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyRune, Rune: ']'})
	if ed.Doc().Trim.Out != 0 {
		t.Fatalf("Trim.Out at duration = %v, want 0", ed.Doc().Trim.Out)
	}
}

func TestEditorAltKeyIgnored(t *testing.T) {
	t.Parallel()
	ed, _ := newTestEditor(t, Options{FPS: 10})

	// Alt+q / Alt+? / Alt+[ must not trigger global shortcuts.
	ed.setPlayhead(2*time.Second, false)
	ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyRune, Rune: 'q', Alt: true})
	if ed.QuitRequested() || ed.QuitPromptOpen() {
		t.Fatal("Alt+q triggered quit")
	}
	ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyRune, Rune: '?', Alt: true})
	if ed.HelpOpen() {
		t.Fatal("Alt+? opened help")
	}
	ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyRune, Rune: '[', Alt: true})
	if ed.Doc().Trim.In != 0 {
		t.Fatalf("Alt+[ mutated Trim.In to %v", ed.Doc().Trim.In)
	}

	// Alt+rune inside rename prompt must not insert into Input.
	ed.renamePrompt = RenamePrompt{Active: true, Input: "ab"}
	ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyRune, Rune: 'x', Alt: true})
	if ed.renamePrompt.Input != "ab" {
		t.Fatalf("Alt+x inserted into rename prompt: got %q, want %q", ed.renamePrompt.Input, "ab")
	}
}

func TestEditorHitTestMatchesHitMapTieBreaker(t *testing.T) {
	t.Parallel()
	ed, _ := newTestEditor(t, Options{FPS: 10})

	first := HitRegion{Kind: HitTrack, Rect: Rect{X: 1, Y: 1, W: 5, H: 1}, Priority: 5}
	second := HitRegion{Kind: HitPlayhead, Rect: Rect{X: 1, Y: 1, W: 5, H: 1}, Priority: 5}
	ed.hitRegions = []HitRegion{first, second}

	got, ok := ed.hitTest(2, 1)
	want, wantOK := HitMap{Regions: ed.hitRegions}.HitTest(2, 1)
	if ok != wantOK || got != want {
		t.Fatalf("Editor.hitTest = (%+v, %v), want HitMap.HitTest (%+v, %v)", got, ok, want, wantOK)
	}
	if got.Kind != HitPlayhead {
		t.Fatalf("expected last-drawn tie-breaker HitPlayhead, got %v", got.Kind)
	}
}

type bytesWithEOFReader struct {
	data []byte
	done bool
}

func (r *bytesWithEOFReader) Read(p []byte) (int, error) {
	if r.done {
		return 0, io.EOF
	}
	r.done = true
	n := copy(p, r.data)
	return n, io.EOF
}

func TestEditorRunProcessesFinalBytesWithEOF(t *testing.T) {
	t.Parallel()
	src := mustWriteEditorFixture(t)
	var out bytes.Buffer
	in := &bytesWithEOFReader{data: []byte("?")}

	err := Run(context.Background(), in, &out, func() (int, int, CellPixels, error) {
		return 100, 30, CellPixels{W: 9, H: 18}, nil
	}, Options{
		SrcPath:  src,
		Graphics: GraphicsText,
		FPS:      10,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !strings.Contains(out.String(), "Keyboard Shortcuts") {
		t.Fatal("final byte '?' delivered alongside io.EOF was not processed before Run exited")
	}
}

func TestEditorViewStatePopulatesActivityAndMarks(t *testing.T) {
	t.Parallel()
	src := writeTestRecording(t, "marks-activity.shot",
		head.Head{Cols: 60, Rows: 20},
		bin.WriterOptions{CoalesceTicks: 0},
		0o600,
		func(w *bin.Writer) {
			_ = w.Output(0, []byte("hello world\r\n"))
			_ = w.Mark(2*time.Second, "m1")
			_ = w.Output(4*time.Second, bytes.Repeat([]byte("x"), 200))
			_ = w.Mark(6*time.Second, "m2")
			_ = w.Exit(8*time.Second, 0)
		},
	)
	ed, idx := newTestEditor(t, Options{SrcPath: src, FPS: 10})
	vs := ed.ViewState()

	if len(vs.Activity) != ed.Layout().Track.W {
		t.Fatalf("len(ViewState.Activity) = %d, want Track.W=%d", len(vs.Activity), ed.Layout().Track.W)
	}
	hasNonZero := false
	for _, v := range vs.Activity {
		if v > 0 {
			hasNonZero = true
			break
		}
	}
	if !hasNonZero {
		t.Error("expected non-zero activity bucket in ViewState.Activity")
	}
	if len(vs.Marks) != len(idx.Marks) || len(vs.Marks) != 2 {
		t.Fatalf("ViewState.Marks = %+v, want 2 marks matching idx.Marks %+v", vs.Marks, idx.Marks)
	}
	for i := range idx.Marks {
		if vs.Marks[i] != idx.Marks[i] {
			t.Errorf("vs.Marks[%d] = %+v, want %+v", i, vs.Marks[i], idx.Marks[i])
		}
	}

	nilEd := NewEditor(nil, Options{FPS: 10})
	nilVS := nilEd.ViewState()
	if nilVS.Activity != nil || nilVS.Marks != nil {
		t.Errorf("nil Index ViewState Activity=%v Marks=%v, want nil", nilVS.Activity, nilVS.Marks)
	}
}

func TestEditorViewStateRecordedAt(t *testing.T) {
	t.Parallel()
	want := time.Date(2026, 12, 25, 9, 21, 0, 0, time.UTC)
	src := writeTestRecording(t, "dated.shot",
		head.Head{Cols: 60, Rows: 20, StartedUnixNS: want.UnixNano()},
		bin.WriterOptions{CoalesceTicks: 0},
		0o600,
		func(w *bin.Writer) {
			_ = w.Output(0, []byte("hello\r\n"))
			_ = w.Exit(time.Second, 0)
		},
	)
	ed, _ := newTestEditor(t, Options{SrcPath: src, FPS: 10})
	got := ed.ViewState().RecordedAt
	if !got.Equal(want) {
		t.Fatalf("ViewState().RecordedAt = %v, want %v", got, want)
	}

	undated := writeTestRecording(t, "undated.shot",
		head.Head{Cols: 60, Rows: 20},
		bin.WriterOptions{CoalesceTicks: 0},
		0o600,
		func(w *bin.Writer) {
			_ = w.Output(0, []byte("hello\r\n"))
			_ = w.Exit(time.Second, 0)
		},
	)
	edUndated, _ := newTestEditor(t, Options{SrcPath: undated, FPS: 10})
	if got := edUndated.ViewState().RecordedAt; !got.IsZero() {
		t.Fatalf("undated ViewState().RecordedAt = %v, want zero", got)
	}

	nilEd := NewEditor(nil, Options{FPS: 10})
	if got := nilEd.ViewState().RecordedAt; !got.IsZero() {
		t.Fatalf("nil Index ViewState().RecordedAt = %v, want zero", got)
	}
}

func TestEditorViewportDoubleClickInfoOverlay(t *testing.T) {
	t.Parallel()
	ed, _ := newTestEditor(t, Options{FPS: 10})

	clock := time.Unix(1000, 0)
	ed.now = func() time.Time { return clock }

	vp := findHit(t, ed, func(r HitRegion) bool { return r.Kind == HitViewport })
	clickVP := func() {
		ed.HandleMouse(MouseEvent{Action: MousePress, Button: MouseButtonLeft, X: vp.Rect.X + 1, Y: vp.Rect.Y + 1})
	}

	// Single click toggles play/pause without opening info overlay.
	clickVP()
	if !ed.Playing() {
		t.Fatal("expected single viewport click to start playback")
	}
	if ed.InfoOpen() {
		t.Fatal("single viewport click must not open info overlay")
	}

	// After the double-click window elapses, another single click toggles play/pause.
	clock = clock.Add(viewportDoubleClickWindow + 50*time.Millisecond)
	clickVP()
	if ed.Playing() {
		t.Fatal("expected delayed viewport click to pause playback")
	}
	if ed.InfoOpen() {
		t.Fatal("delayed viewport click must not open info overlay")
	}

	// Two quick clicks toggle InfoOpen on without toggling play a second time.
	clock = clock.Add(1 * time.Second)
	clickVP()
	playingAfterFirst := ed.Playing()
	clock = clock.Add(150 * time.Millisecond)
	clickVP()
	if !ed.InfoOpen() {
		t.Fatal("expected double-click on viewport to open info overlay")
	}
	if ed.Playing() != playingAfterFirst {
		t.Fatal("second click of double-click must not toggle play/pause again")
	}
	if !ed.ViewState().InfoOpen {
		t.Fatal("ViewState.InfoOpen should be true")
	}
	if rendered := ed.Render(); !strings.Contains(rendered, "Recording Info") {
		t.Fatal("expected Render() output to contain Recording Info modal")
	}

	// Esc closes InfoOpen.
	ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyEsc})
	if ed.InfoOpen() {
		t.Fatal("expected Esc to close info overlay")
	}

	// Clicking anywhere (e.g. Play button) while InfoOpen closes it without firing the button.
	clock = clock.Add(1 * time.Second)
	clickVP()
	clock = clock.Add(100 * time.Millisecond)
	clickVP()
	if !ed.InfoOpen() {
		t.Fatal("expected second double-click to reopen info overlay")
	}
	playingBeforeClose := ed.Playing()
	playBtn := findHit(t, ed, func(r HitRegion) bool { return r.Kind == HitButton && r.Button == BtnPlay })
	ed.HandleMouse(MouseEvent{Action: MousePress, Button: MouseButtonLeft, X: playBtn.Rect.X, Y: playBtn.Rect.Y})
	if ed.InfoOpen() {
		t.Fatal("expected click anywhere to close info overlay")
	}
	if ed.Playing() != playingBeforeClose {
		t.Fatal("click that closes info overlay must not fire underlying button")
	}

	// Modal precedence: QuitPrompt/RenamePrompt/HelpOpen block opening InfoOpen.
	ed.quitPrompt = true
	clock = clock.Add(1 * time.Second)
	clickVP()
	clock = clock.Add(100 * time.Millisecond)
	clickVP()
	if ed.InfoOpen() {
		t.Fatal("viewport double-click must be ignored while quitPrompt is open")
	}
	ed.quitPrompt = false

	ed.helpOpen = true
	clock = clock.Add(1 * time.Second)
	clickVP()
	if ed.HelpOpen() {
		t.Fatal("click should dismiss helpOpen")
	}
	if ed.InfoOpen() {
		t.Fatal("dismissing helpOpen must not open info overlay")
	}
}

func TestEditorClosingOverlaysClearsPreviewInnerWithoutImage(t *testing.T) {
	t.Parallel()

	for _, mode := range []GraphicsMode{GraphicsHalfBlock, GraphicsText, GraphicsKitty} {
		t.Run(mode.String(), func(t *testing.T) {
			t.Parallel()
			ed, _ := newTestEditor(t, Options{FPS: 10})
			ed.SetGraphicsMode(mode, false)
			ed.idx = nil
			ed.lastImg = nil

			inner := ed.layout.PreviewInner
			if inner.Empty() {
				t.Fatal("expected non-empty PreviewInner")
			}

			// Open InfoOpen and verify modal text renders inside PreviewInner.
			ed.infoOpen = true
			openFrame := ed.Render()
			if !strings.Contains(openFrame, "Recording Info") {
				t.Fatal("expected Recording Info modal when InfoOpen=true")
			}

			// Dismiss via Esc and verify every cell of PreviewInner is cleared with spaces.
			ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyEsc})
			if ed.InfoOpen() {
				t.Fatal("expected Esc to close info overlay")
			}
			closedFrame := ed.Render()
			if strings.Contains(closedFrame, "Recording Info") {
				t.Fatal("closed frame must not contain Recording Info modal text")
			}
			grid := renderVirtualGrid(closedFrame, ed.layout.Cols, ed.layout.Rows, 'X')
			for y := inner.Y; y < inner.Y+inner.H; y++ {
				for x := inner.X; x < inner.X+inner.W; x++ {
					if grid[y][x] != ' ' {
						t.Fatalf("PreviewInner not cleared at (%d,%d): got %q", x, y, grid[y][x])
					}
				}
			}
		})
	}
}

func TestEditorCtrlCClosesModalAndMarksDirty(t *testing.T) {
	t.Parallel()
	ed, _ := newTestEditor(t, Options{FPS: 10})
	ed.SetGraphicsMode(GraphicsKitty, false)
	ed.lastImg = nil
	ed.kittyDirty = false

	ed.helpOpen = true
	ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyCtrlC})
	if ed.HelpOpen() {
		t.Fatal("expected Ctrl+C to close helpOpen")
	}
	if !ed.kittyDirty {
		t.Fatal("expected kittyDirty=true after closing helpOpen via Ctrl+C")
	}

	ed.kittyDirty = false
	ed.infoOpen = true
	ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyCtrlC})
	if ed.InfoOpen() {
		t.Fatal("expected Ctrl+C to close infoOpen")
	}
	if !ed.kittyDirty {
		t.Fatal("expected kittyDirty=true after closing infoOpen via Ctrl+C")
	}
}

func TestEditorAddSceneFlow(t *testing.T) {
	t.Parallel()
	ed, _ := newTestEditor(t, Options{FPS: 10})
	ed.doc.Spans = []SpanItem{
		{ID: 1, Type: event.SpanScene, Name: "setup", Start: 0, End: 4 * time.Second},
	}
	ed.doc.Normalize()
	ed.selectedSpan = 0
	ed.doc.MarkSaved()
	_ = ed.Render()

	// Pressing 'a' without a selection shows a toast and does not open the prompt.
	ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyRune, Rune: 'a'})
	if ed.renamePrompt.Active {
		t.Fatal("expected prompt inactive when pressing 'a' without selection")
	}
	if ed.StatusToast() != "Select a range first to add a scene" {
		t.Fatalf("toast = %q, want %q", ed.StatusToast(), "Select a range first to add a scene")
	}

	// Overlapping selection shows immediate feedback before typing a name.
	ed.sel = Selection{HasSel: true, SelStart: 2 * time.Second, SelEnd: 6 * time.Second}
	ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyRune, Rune: 'a'})
	if ed.renamePrompt.Active {
		t.Fatal("expected prompt inactive for overlapping selection")
	}
	if !strings.Contains(ed.StatusToast(), "overlaps") {
		t.Fatalf("expected overlap toast, got %q", ed.StatusToast())
	}

	// Valid non-overlapping selection opens create prompt via 'a'; Esc cancels without mutation.
	ed.sel = Selection{HasSel: true, SelStart: 5 * time.Second, SelEnd: 8 * time.Second}
	ed.markActive = true
	ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyRune, Rune: 'a'})
	if !ed.renamePrompt.Active || !ed.renamePrompt.Create {
		t.Fatalf("expected create prompt active, got %+v", ed.renamePrompt)
	}
	for _, r := range "temp" {
		ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyRune, Rune: r})
	}
	ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyEsc})
	if ed.renamePrompt.Active {
		t.Fatal("expected Esc to close prompt")
	}
	if len(ed.doc.Spans) != 1 || ed.doc.Dirty() {
		t.Fatalf("expected Esc cancel to leave doc unchanged, spans=%d dirty=%v", len(ed.doc.Spans), ed.doc.Dirty())
	}

	// Re-open via clicking BtnAddScene pill, type name with whitespace, Enter commits.
	_ = ed.Render()
	addBtn := findHit(t, ed, func(r HitRegion) bool { return r.Kind == HitButton && r.Button == BtnAddScene })
	ed.HandleMouse(MouseEvent{X: addBtn.Rect.X, Y: addBtn.Rect.Y, Button: MouseButtonLeft, Action: MousePress})
	if !ed.renamePrompt.Active || !ed.renamePrompt.Create {
		t.Fatalf("expected BtnAddScene click to open create prompt, got %+v", ed.renamePrompt)
	}
	for _, r := range "  demo  " {
		ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyRune, Rune: r})
	}
	ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyEnter})
	if ed.renamePrompt.Active {
		t.Fatal("expected Enter to close prompt")
	}
	if len(ed.doc.Spans) != 2 {
		t.Fatalf("expected 2 spans after adding scene, got %+v", ed.doc.Spans)
	}
	if ed.selectedSpan != 1 || ed.doc.Spans[1].Name != "demo" || ed.doc.Spans[1].Type != event.SpanScene {
		t.Fatalf("expected new scene selected at index 1, got sel=%d spans=%+v", ed.selectedSpan, ed.doc.Spans)
	}
	if ed.sel.HasSel || ed.markActive {
		t.Fatalf("expected selection cleared after add, got sel=%+v markActive=%v", ed.sel, ed.markActive)
	}
	if ed.StatusToast() != "Added scene demo" {
		t.Fatalf("toast = %q, want %q", ed.StatusToast(), "Added scene demo")
	}
	if !ed.hist.CanUndo() || !ed.doc.Dirty() {
		t.Fatalf("expected undo available and doc dirty, canUndo=%v dirty=%v", ed.hist.CanUndo(), ed.doc.Dirty())
	}

	// Undo restores doc back to clean SavedRev state.
	ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyCtrlZ})
	if len(ed.doc.Spans) != 1 || ed.doc.Dirty() {
		t.Fatalf("expected Undo to restore 1 clean span, spans=%d dirty=%v", len(ed.doc.Spans), ed.doc.Dirty())
	}
}

func TestEditorPlayheadCapScrubAndShiftSelect(t *testing.T) {
	t.Parallel()
	ed, _ := newTestEditor(t, Options{FPS: 10})
	ed.doc.Spans = nil
	ed.doc.Normalize()

	track := ed.Layout().Track
	ruler := ed.Layout().Ruler
	if track.H < 4 {
		t.Fatalf("expected track.H >= 4, got %d", track.H)
	}

	basePlayhead := ed.doc.Duration / 2
	ed.setPlayhead(basePlayhead, false)
	_ = ed.Render()
	playCol := TimeToCol(ed.playhead, track, ed.viewStart, ed.viewEnd)
	anchorTime := ColToTime(playCol, track, ed.viewStart, ed.viewEnd)

	// Dragging on the playhead column below the top cap starts DragSelect, not DragPlayhead.
	dragEndX := track.X + (track.W*3)/4
	dragEndTime := ColToTime(dragEndX, track, ed.viewStart, ed.viewEnd)
	ed.HandleMouse(MouseEvent{X: playCol, Y: track.Y + 1, Button: MouseButtonLeft, Action: MousePress})
	if ed.drag.Kind != DragSelect {
		t.Fatalf("press at (%d,%d) started drag %v, want DragSelect", playCol, track.Y+1, ed.drag.Kind)
	}
	ed.HandleMouse(MouseEvent{X: dragEndX, Y: track.Y + 1, Button: MouseButtonLeft, Action: MouseDrag})
	ed.HandleMouse(MouseEvent{X: dragEndX, Y: track.Y + 1, Button: MouseButtonLeft, Action: MouseRelease})
	if ed.playhead != basePlayhead {
		t.Fatalf("playhead moved to %v after dragging track body on ┃, want %v", ed.playhead, basePlayhead)
	}
	if !ed.Selection().HasSel || ed.Selection().SelStart != anchorTime || ed.Selection().SelEnd != dragEndTime {
		t.Fatalf("selection after dragging on ┃ = %+v, want [%v, %v]", ed.Selection(), anchorTime, dragEndTime)
	}

	// Regular press/drag on top ▼ cap row still scrubs (DragPlayhead).
	ed.sel = Selection{}
	scrubX := track.X + track.W/3
	scrubTime := ColToTime(scrubX, track, ed.viewStart, ed.viewEnd)
	ed.HandleMouse(MouseEvent{X: playCol, Y: track.Y, Button: MouseButtonLeft, Action: MousePress})
	if ed.drag.Kind != DragPlayhead {
		t.Fatalf("press on cap (%d,%d) started drag %v, want DragPlayhead", playCol, track.Y, ed.drag.Kind)
	}
	ed.HandleMouse(MouseEvent{X: scrubX, Y: track.Y, Button: MouseButtonLeft, Action: MouseDrag})
	ed.HandleMouse(MouseEvent{X: scrubX, Y: track.Y, Button: MouseButtonLeft, Action: MouseRelease})
	if ed.Selection().HasSel {
		t.Fatalf("expected no selection after scrubbing cap, got %+v", ed.Selection())
	}
	if ed.playhead != scrubTime {
		t.Fatalf("playhead after cap scrub = %v, want %v", ed.playhead, scrubTime)
	}

	// Regular press/drag on HitRuler still scrubs (DragPlayhead).
	rulerScrubX := track.X + track.W/4
	rulerScrubTime := ColToTime(rulerScrubX, track, ed.viewStart, ed.viewEnd)
	ed.HandleMouse(MouseEvent{X: rulerScrubX, Y: ruler.Y, Button: MouseButtonLeft, Action: MousePress})
	if ed.drag.Kind != DragPlayhead {
		t.Fatalf("press on ruler started drag %v, want DragPlayhead", ed.drag.Kind)
	}
	ed.HandleMouse(MouseEvent{X: rulerScrubX, Y: ruler.Y, Button: MouseButtonLeft, Action: MouseRelease})
	if ed.playhead != rulerScrubTime {
		t.Fatalf("playhead after ruler click = %v, want %v", ed.playhead, rulerScrubTime)
	}

	// Shift+click on HitTrack selects [playhead, clickTime] and drags from playhead.
	ed.setPlayhead(basePlayhead, false)
	ed.markActive = true
	ed.playing = true
	_ = ed.Render()
	shiftX := track.X + (track.W*3)/4
	shiftTime := ColToTime(shiftX, track, ed.viewStart, ed.viewEnd)
	shiftDragX := track.X + (track.W*4)/5
	shiftDragTime := ColToTime(shiftDragX, track, ed.viewStart, ed.viewEnd)
	ed.HandleMouse(MouseEvent{X: shiftX, Y: track.Y + 1, Button: MouseButtonLeft, Action: MousePress, Shift: true})
	if ed.playing || ed.markActive {
		t.Fatalf("expected playing=false markActive=false after Shift+click, got playing=%v markActive=%v", ed.playing, ed.markActive)
	}
	if ed.drag.Kind != DragSelect || ed.drag.Anchor != basePlayhead {
		t.Fatalf("drag after Shift+click = {Kind:%v Anchor:%v}, want {DragSelect %v}", ed.drag.Kind, ed.drag.Anchor, basePlayhead)
	}
	if !ed.Selection().HasSel || ed.Selection().SelStart != basePlayhead || ed.Selection().SelEnd != shiftTime {
		t.Fatalf("sel after Shift+click on track = %+v, want [%v, %v]", ed.Selection(), basePlayhead, shiftTime)
	}
	ed.HandleMouse(MouseEvent{X: shiftDragX, Y: track.Y + 1, Button: MouseButtonLeft, Action: MouseDrag, Shift: true})
	ed.HandleMouse(MouseEvent{X: shiftDragX, Y: track.Y + 1, Button: MouseButtonLeft, Action: MouseRelease, Shift: true})
	if ed.Selection().SelStart != basePlayhead || ed.Selection().SelEnd != shiftDragTime {
		t.Fatalf("sel after Shift+drag on track = %+v, want [%v, %v]", ed.Selection(), basePlayhead, shiftDragTime)
	}
	if ed.playhead != basePlayhead {
		t.Fatalf("playhead changed after Shift+click on track: got %v, want %v", ed.playhead, basePlayhead)
	}

	// Shift+click on HitRuler selects [playhead, clickTime] and drags from playhead.
	rulerShiftX := track.X + track.W/5
	rulerShiftTime := ColToTime(rulerShiftX, track, ed.viewStart, ed.viewEnd)
	ed.HandleMouse(MouseEvent{X: rulerShiftX, Y: ruler.Y, Button: MouseButtonLeft, Action: MousePress, Shift: true})
	if ed.drag.Kind != DragSelect || ed.drag.Anchor != basePlayhead {
		t.Fatalf("drag after Shift+click on ruler = {Kind:%v Anchor:%v}, want {DragSelect %v}", ed.drag.Kind, ed.drag.Anchor, basePlayhead)
	}
	if !ed.Selection().HasSel || ed.Selection().SelStart != basePlayhead || ed.Selection().SelEnd != rulerShiftTime {
		t.Fatalf("sel after Shift+click on ruler = %+v, want [%v, %v]", ed.Selection(), basePlayhead, rulerShiftTime)
	}
	ed.HandleMouse(MouseEvent{X: rulerShiftX, Y: ruler.Y, Button: MouseButtonLeft, Action: MouseRelease, Shift: true})
	if ed.playhead != basePlayhead {
		t.Fatalf("playhead changed after Shift+click on ruler: got %v, want %v", ed.playhead, basePlayhead)
	}

	// Shift+click on HitPlayhead cap also starts DragSelect anchored at playhead.
	capPlayCol := TimeToCol(ed.playhead, track, ed.viewStart, ed.viewEnd)
	capShiftDragX := track.X + (track.W*3)/5
	capShiftDragTime := ColToTime(capShiftDragX, track, ed.viewStart, ed.viewEnd)
	ed.HandleMouse(MouseEvent{X: capPlayCol, Y: track.Y, Button: MouseButtonLeft, Action: MousePress, Shift: true})
	if ed.drag.Kind != DragSelect || ed.drag.Anchor != basePlayhead {
		t.Fatalf("drag after Shift+click on playhead cap = {Kind:%v Anchor:%v}, want {DragSelect %v}", ed.drag.Kind, ed.drag.Anchor, basePlayhead)
	}
	ed.HandleMouse(MouseEvent{X: capShiftDragX, Y: track.Y, Button: MouseButtonLeft, Action: MouseDrag, Shift: true})
	ed.HandleMouse(MouseEvent{X: capShiftDragX, Y: track.Y, Button: MouseButtonLeft, Action: MouseRelease, Shift: true})
	if ed.Selection().SelStart != basePlayhead || ed.Selection().SelEnd != capShiftDragTime {
		t.Fatalf("sel after Shift+drag from playhead cap = %+v, want [%v, %v]", ed.Selection(), basePlayhead, capShiftDragTime)
	}
	if ed.playhead != basePlayhead {
		t.Fatalf("playhead changed after Shift+click on cap: got %v, want %v", ed.playhead, basePlayhead)
	}
}

func TestEditorDeleteScene(t *testing.T) {
	t.Parallel()

	t.Run("d and KeyDelete delete selected scene with undo/redo", func(t *testing.T) {
		t.Parallel()
		ed, _ := newTestEditor(t, Options{FPS: 10})
		ed.doc.Spans = []SpanItem{
			{ID: 1, Type: event.SpanScene, Name: "intro", Start: 0, End: 6 * time.Second},
			{ID: 2, Type: event.SpanHidden, Name: "secret", Start: 2 * time.Second, End: 4 * time.Second},
			{ID: 3, Type: event.SpanScene, Name: "", Start: 6 * time.Second, End: 10 * time.Second},
		}
		ed.doc.Normalize()
		ed.doc.MarkSaved()
		ed.selectedSpan = 0

		// 'd' deletes "intro" scene, keeps nested hidden span with Parent=0.
		ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyRune, Rune: 'd'})
		if len(ed.doc.Spans) != 2 {
			t.Fatalf("expected 2 spans after 'd', got %+v", ed.doc.Spans)
		}
		if ed.doc.Spans[0].Type != event.SpanHidden || ed.doc.Spans[0].Parent != 0 {
			t.Fatalf("expected nested hidden span intact with Parent=0, got %+v", ed.doc.Spans[0])
		}
		if ed.StatusToast() != "Deleted scene intro" {
			t.Fatalf("toast = %q, want %q", ed.StatusToast(), "Deleted scene intro")
		}
		if !ed.doc.Dirty() || !ed.hist.CanUndo() {
			t.Fatalf("expected dirty and undoable after delete, dirty=%v canUndo=%v", ed.doc.Dirty(), ed.hist.CanUndo())
		}

		// Undo restores scene and clean state.
		ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyCtrlZ})
		if len(ed.doc.Spans) != 3 || ed.doc.Dirty() {
			t.Fatalf("expected 3 clean spans after undo, len=%d dirty=%v", len(ed.doc.Spans), ed.doc.Dirty())
		}
		if ed.doc.Spans[1].Parent != ed.doc.Spans[0].ID {
			t.Fatalf("expected hidden parent restored after undo, spans=%+v", ed.doc.Spans)
		}

		// Redo reapplies delete.
		ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyCtrlY})
		if len(ed.doc.Spans) != 2 || !ed.doc.Dirty() {
			t.Fatalf("expected 2 dirty spans after redo, len=%d dirty=%v", len(ed.doc.Spans), ed.doc.Dirty())
		}

		// KeyDelete deletes unnamed scene at index 1 using fallback name "scene".
		ed.selectedSpan = 1
		ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyDelete})
		if len(ed.doc.Spans) != 1 || ed.doc.Spans[0].Type != event.SpanHidden {
			t.Fatalf("expected only hidden span left after KeyDelete, got %+v", ed.doc.Spans)
		}
		if ed.selectedSpan != 0 {
			t.Fatalf("expected selectedSpan clamped to 0, got %d", ed.selectedSpan)
		}
		if ed.StatusToast() != "Deleted scene scene" {
			t.Fatalf("toast = %q, want %q", ed.StatusToast(), "Deleted scene scene")
		}
	})

	t.Run("no selection and hidden span leave doc unchanged", func(t *testing.T) {
		t.Parallel()
		ed, _ := newTestEditor(t, Options{FPS: 10})
		ed.doc.Spans = []SpanItem{
			{ID: 1, Type: event.SpanHidden, Name: "secret", Start: 1 * time.Second, End: 3 * time.Second},
		}
		ed.doc.Normalize()
		ed.doc.MarkSaved()

		ed.selectedSpan = -1
		ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyRune, Rune: 'd'})
		if len(ed.doc.Spans) != 1 || ed.doc.Dirty() {
			t.Fatalf("expected doc unchanged with no selection, spans=%d dirty=%v", len(ed.doc.Spans), ed.doc.Dirty())
		}
		if ed.StatusToast() != "No span selected" {
			t.Fatalf("toast = %q, want %q", ed.StatusToast(), "No span selected")
		}

		ed.selectedSpan = 0
		ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyRune, Rune: 'd'})
		if len(ed.doc.Spans) != 1 || ed.doc.Dirty() {
			t.Fatalf("expected doc unchanged for SpanHidden, spans=%d dirty=%v", len(ed.doc.Spans), ed.doc.Dirty())
		}
		if ed.StatusToast() != "Use u to unhide a hidden span" {
			t.Fatalf("toast = %q, want %q", ed.StatusToast(), "Use u to unhide a hidden span")
		}
	})

	t.Run("modal precedence in RenamePrompt and QuitPrompt", func(t *testing.T) {
		t.Parallel()
		ed, _ := newTestEditor(t, Options{FPS: 10})
		ed.doc.Spans = []SpanItem{
			{ID: 1, Type: event.SpanScene, Name: "intro", Start: 0, End: 5 * time.Second},
		}
		ed.doc.Normalize()
		ed.doc.MarkSaved()
		ed.selectedSpan = 0

		// Typing 'd' inside RenamePrompt inserts 'd' instead of deleting scene.
		ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyRune, Rune: 'r'})
		ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyRune, Rune: 'd'})
		if !ed.renamePrompt.Active || ed.renamePrompt.Input != "introd" {
			t.Fatalf("expected renamePrompt input %q, got %+v", "introd", ed.renamePrompt)
		}
		if len(ed.doc.Spans) != 1 {
			t.Fatalf("expected scene preserved while typing 'd' in RenamePrompt, got %+v", ed.doc.Spans)
		}
		ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyEsc})

		// 'd' inside QuitPrompt discards & quits instead of deleting scene.
		ed.quitPrompt = true
		ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyRune, Rune: 'd'})
		if !ed.quit || ed.quitPrompt {
			t.Fatalf("expected QuitPrompt 'd' to quit, quit=%v quitPrompt=%v", ed.quit, ed.quitPrompt)
		}
		if len(ed.doc.Spans) != 1 {
			t.Fatalf("expected scene preserved when discarding in QuitPrompt, got %+v", ed.doc.Spans)
		}
	})
}

func TestEditorResizeClearsScreenAndPreviewInnerBeforeKitty(t *testing.T) {
	t.Parallel()

	ed, _ := newTestEditor(t, Options{FPS: 10})
	ed.SetGraphicsMode(GraphicsKitty, false)
	img := image.NewRGBA(image.Rect(0, 0, 16, 16))
	ed.lastImg = img
	_ = ed.Render()

	// Resize to a larger window and render once.
	ed.Resize(160, 48, CellPixels{W: 9, H: 18})
	frame := ed.Render()

	// Whole frame is wrapped in a single synchronized-update block.
	if !strings.HasPrefix(frame, syncBegin) {
		t.Fatal("expected resized frame to start with syncBegin")
	}
	if !strings.HasSuffix(frame, syncEnd) {
		t.Fatal("expected resized frame to end with syncEnd")
	}
	if got := strings.Count(frame, syncBegin); got != 1 {
		t.Fatalf("syncBegin count = %d, want 1", got)
	}
	if got := strings.Count(frame, syncEnd); got != 1 {
		t.Fatalf("syncEnd count = %d, want 1", got)
	}

	// Screen clear with canvas background precedes chrome.
	clearSeq := syncBegin + bgCanvas + "\x1b[2J"
	if !strings.HasPrefix(frame, clearSeq) {
		t.Fatalf("expected resized frame to begin with %q", clearSeq)
	}
	chromeIdx := strings.Index(frame, "shellshot edit")
	if chromeIdx < len(clearSeq) {
		t.Fatalf("expected chrome after screen clear, chromeIdx=%d clearLen=%d", chromeIdx, len(clearSeq))
	}

	// PreviewInner is cleared with bgCanvas spaces after chrome and before Kitty APC.
	previewClear := clearPreviewInner(ed.layout.PreviewInner)
	if previewClear == "" {
		t.Fatal("expected non-empty clearPreviewInner sequence")
	}
	previewClearIdx := strings.Index(frame, previewClear)
	if previewClearIdx <= chromeIdx {
		t.Fatalf("expected clearPreviewInner after chrome, previewClearIdx=%d chromeIdx=%d", previewClearIdx, chromeIdx)
	}
	kittyIdx := strings.Index(frame, "\x1b_G")
	if kittyIdx <= previewClearIdx+len(previewClear)-1 {
		t.Fatalf("expected Kitty APC sequence after clearPreviewInner, kittyIdx=%d previewClearEnd=%d", kittyIdx, previewClearIdx+len(previewClear))
	}

	// Subsequent Render without Resize must not emit \x1b[2J.
	nextFrame := ed.Render()
	if strings.Contains(nextFrame, "\x1b[2J") {
		t.Fatal("unexpected \\x1b[2J on non-resize Render")
	}
}

func TestEditorPlaybackTrailingHiddenSpan(t *testing.T) {
	t.Parallel()

	t.Run("stops before trailing hidden span when showHidden is false", func(t *testing.T) {
		ed, idx := newTestEditor(t, Options{FPS: 10})
		dur := ed.Doc().Duration
		tailStart := dur - 2*time.Second
		if err := ed.Doc().HideRange(tailStart, dur); err != nil {
			t.Fatalf("HideRange: %v", err)
		}

		wantEnd := tailStart - 1
		ed.setPlayhead(tailStart-50*time.Millisecond, false)
		ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyRune, Rune: ' '})
		ed.Tick(100 * time.Millisecond)

		if ed.Playing() {
			t.Fatal("expected playback to stop before trailing hidden span")
		}
		if ed.Playhead() != wantEnd {
			t.Fatalf("playhead = %v, want %v", ed.Playhead(), wantEnd)
		}
		if !idx.IsVisible(ed.Playhead(), ed.Doc(), false) {
			t.Fatalf("stopped playhead %v is not visible", ed.Playhead())
		}

		// Pressing Space again restarts playback from the start of the visible range.
		ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyRune, Rune: ' '})
		if !ed.Playing() || ed.Playhead() != 0 {
			t.Fatalf("restart: playing=%v playhead=%v, want true/0", ed.Playing(), ed.Playhead())
		}
	})

	t.Run("loops to first visible time without entering trailing hidden span", func(t *testing.T) {
		ed, idx := newTestEditor(t, Options{FPS: 10})
		dur := ed.Doc().Duration
		leadEnd := 1 * time.Second
		tailStart := dur - 2*time.Second
		if err := ed.Doc().HideRange(0, leadEnd); err != nil {
			t.Fatalf("HideRange lead: %v", err)
		}
		if err := ed.Doc().HideRange(tailStart, dur); err != nil {
			t.Fatalf("HideRange tail: %v", err)
		}

		ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyRune, Rune: 'o'}) // enable loop
		ed.setPlayhead(tailStart-50*time.Millisecond, false)
		ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyRune, Rune: ' '})
		ed.Tick(100 * time.Millisecond)

		if !ed.Playing() {
			t.Fatal("expected loop playback to stay playing")
		}
		if ed.Playhead() != leadEnd {
			t.Fatalf("loop playhead = %v, want %v", ed.Playhead(), leadEnd)
		}
		if !idx.IsVisible(ed.Playhead(), ed.Doc(), false) {
			t.Fatalf("looped playhead %v is not visible", ed.Playhead())
		}
	})

	t.Run("plays through to duration when showHidden is true", func(t *testing.T) {
		ed, _ := newTestEditor(t, Options{FPS: 10})
		dur := ed.Doc().Duration
		tailStart := dur - 2*time.Second
		if err := ed.Doc().HideRange(tailStart, dur); err != nil {
			t.Fatalf("HideRange: %v", err)
		}

		ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyRune, Rune: 'v'}) // showHidden = true
		ed.setPlayhead(tailStart-50*time.Millisecond, false)
		ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyRune, Rune: ' '})
		ed.Tick(100 * time.Millisecond)

		if !ed.Playing() {
			t.Fatal("expected playback to continue into trailing hidden span when showHidden=true")
		}
		if ed.Playhead() != tailStart+50*time.Millisecond {
			t.Fatalf("playhead = %v, want %v", ed.Playhead(), tailStart+50*time.Millisecond)
		}

		ed.Tick(3 * time.Second)
		if ed.Playing() || ed.Playhead() != dur {
			t.Fatalf("at end: playing=%v playhead=%v, want false/%v", ed.Playing(), ed.Playhead(), dur)
		}
	})

	t.Run("respects hidden tail at trimOut and exact trimOut without hidden tail", func(t *testing.T) {
		ed, _ := newTestEditor(t, Options{FPS: 10})
		ed.Doc().SetTrimOut(8 * time.Second)
		if err := ed.Doc().HideRange(6*time.Second, 8*time.Second); err != nil {
			t.Fatalf("HideRange: %v", err)
		}

		ed.setPlayhead(5950*time.Millisecond, false)
		ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyRune, Rune: ' '})
		ed.Tick(100 * time.Millisecond)
		if ed.Playing() || ed.Playhead() != 6*time.Second-1 {
			t.Fatalf("trimmed hidden tail: playing=%v playhead=%v, want false/%v", ed.Playing(), ed.Playhead(), 6*time.Second-1)
		}

		// Remove the hidden span; playback now stops exactly at Trim.Out.
		for i := len(ed.Doc().Spans) - 1; i >= 0; i-- {
			if s := ed.Doc().Spans[i]; s.Type == event.SpanHidden {
				if err := ed.Doc().Unhide(s.Start, s.End); err != nil {
					t.Fatalf("Unhide: %v", err)
				}
			}
		}
		ed.setPlayhead(7950*time.Millisecond, false)
		ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyRune, Rune: ' '})
		ed.Tick(100 * time.Millisecond)
		if ed.Playing() || ed.Playhead() != 8*time.Second {
			t.Fatalf("trimmed visible tail: playing=%v playhead=%v, want false/8s", ed.Playing(), ed.Playhead())
		}
	})
}

func TestEditorPlaybackAllHiddenStopsSafely(t *testing.T) {
	t.Parallel()

	for _, loop := range []bool{false, true} {
		ed, _ := newTestEditor(t, Options{FPS: 10})
		ed.Doc().SetTrimIn(2 * time.Second)
		ed.Doc().SetTrimOut(6 * time.Second)
		if err := ed.Doc().HideRange(2*time.Second, 6*time.Second); err != nil {
			t.Fatalf("HideRange: %v", err)
		}
		ed.loop = loop
		ed.setPlayhead(3*time.Second, false)

		// togglePlay refuses to start when nothing is visible.
		ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyRune, Rune: ' '})
		if ed.Playing() {
			t.Fatalf("loop=%v: expected togglePlay not to start on all-hidden range", loop)
		}

		// Even if playing was already true, Tick stops immediately without looping.
		ed.playing = true
		ed.Tick(100 * time.Millisecond)
		if ed.Playing() {
			t.Fatalf("loop=%v: expected Tick to stop on all-hidden range", loop)
		}
		if ed.Playhead() != 3*time.Second {
			t.Fatalf("loop=%v: playhead = %v, want unchanged 3s", loop, ed.Playhead())
		}
	}
}

func TestEditorShiftArrowSeeksSelectedSpanEdges(t *testing.T) {
	t.Parallel()

	t.Run("Shift+Down and Shift+Up seek exact End and Start without changing selection", func(t *testing.T) {
		ed, _ := newTestEditor(t, Options{FPS: 10})
		if ed.SelectedSpan() != 0 {
			t.Fatalf("initial selectedSpan = %d, want 0", ed.SelectedSpan())
		}
		s := ed.Doc().Spans[0]
		if s.Start != 0 || s.End != 4*time.Second {
			t.Fatalf("fixture span[0] = [%v, %v], want [0s, 4s]", s.Start, s.End)
		}

		// Shift+Down stops playback and jumps to exact span End without changing selectedSpan.
		ed.playing = true
		ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyDown, Shift: true})
		if ed.Playing() {
			t.Fatal("expected Shift+Down to stop playback")
		}
		if ed.Playhead() != s.End {
			t.Fatalf("after Shift+Down: playhead = %v, want %v", ed.Playhead(), s.End)
		}
		if ed.SelectedSpan() != 0 {
			t.Fatalf("after Shift+Down: selectedSpan = %d, want 0", ed.SelectedSpan())
		}

		// Scrub away, then Shift+Up stops playback and jumps back to exact span Start.
		ed.setPlayhead(2*time.Second+500*time.Millisecond, false)
		ed.playing = true
		ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyUp, Shift: true})
		if ed.Playing() {
			t.Fatal("expected Shift+Up to stop playback")
		}
		if ed.Playhead() != s.Start {
			t.Fatalf("after Shift+Up: playhead = %v, want %v", ed.Playhead(), s.Start)
		}
		if ed.SelectedSpan() != 0 {
			t.Fatalf("after Shift+Up: selectedSpan = %d, want 0", ed.SelectedSpan())
		}
	})

	t.Run("mark after Shift+Down lands at exact span End", func(t *testing.T) {
		ed, _ := newTestEditor(t, Options{FPS: 10})
		s := ed.Doc().Spans[0]

		ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyDown, Shift: true})
		ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyRune, Rune: 'm'})
		if !ed.markActive || !ed.sel.HasSel {
			t.Fatalf("expected active mark selection after 'm', got markActive=%v sel=%+v", ed.markActive, ed.sel)
		}
		if ed.sel.SelStart != s.End || ed.sel.SelEnd != s.End {
			t.Fatalf("mark selection = [%v, %v], want [%v, %v]", ed.sel.SelStart, ed.sel.SelEnd, s.End, s.End)
		}
	})

	t.Run("no-op when no span is selected or spans are empty", func(t *testing.T) {
		ed, _ := newTestEditor(t, Options{FPS: 10})
		ed.selectedSpan = -1
		ed.setPlayhead(1500*time.Millisecond, false)
		ed.playing = true

		ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyDown, Shift: true})
		ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyUp, Shift: true})
		if !ed.Playing() {
			t.Fatal("expected no-op with selectedSpan=-1 not to stop playback")
		}
		if ed.Playhead() != 1500*time.Millisecond {
			t.Fatalf("playhead with selectedSpan=-1 = %v, want 1.5s", ed.Playhead())
		}
		if ed.SelectedSpan() != -1 {
			t.Fatalf("selectedSpan = %d, want -1", ed.SelectedSpan())
		}

		ed.Doc().Spans = nil
		ed.selectedSpan = 0
		ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyDown, Shift: true})
		ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyUp, Shift: true})
		if !ed.Playing() {
			t.Fatal("expected no-op with empty spans not to stop playback")
		}
		if ed.Playhead() != 1500*time.Millisecond {
			t.Fatalf("playhead with empty spans = %v, want 1.5s", ed.Playhead())
		}
	})

	t.Run("plain Up and Down still move selected span", func(t *testing.T) {
		ed, _ := newTestEditor(t, Options{FPS: 10})
		if ed.SelectedSpan() != 0 {
			t.Fatalf("initial selectedSpan = %d, want 0", ed.SelectedSpan())
		}
		s1 := ed.Doc().Spans[1]

		ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyDown})
		if ed.SelectedSpan() != 1 || ed.Playhead() != s1.Start {
			t.Fatalf("after plain Down: selectedSpan=%d playhead=%v, want 1/%v", ed.SelectedSpan(), ed.Playhead(), s1.Start)
		}

		s0 := ed.Doc().Spans[0]
		ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyUp})
		if ed.SelectedSpan() != 0 || ed.Playhead() != s0.Start {
			t.Fatalf("after plain Up: selectedSpan=%d playhead=%v, want 0/%v", ed.SelectedSpan(), ed.Playhead(), s0.Start)
		}
	})
}

func TestNewEditorInitialSelectedSpan(t *testing.T) {
	t.Parallel()

	t.Run("leading hidden span selects following scene", func(t *testing.T) {
		path := writeTestRecording(t, "leading-hidden.shot",
			head.Head{Cols: 40, Rows: 10},
			bin.WriterOptions{CoalesceTicks: 0},
			0o600,
			func(w *bin.Writer) {
				_ = w.Span(0, event.Span{Op: event.SpanBegin, ID: 1, Type: event.SpanHidden, Name: "intro"})
				_ = w.WriteEvent(0, event.KindOut, []byte("boot\r\n"))
				_ = w.Span(2*time.Second, event.Span{Op: event.SpanEnd, ID: 1})
				_ = w.Span(2*time.Second, event.Span{Op: event.SpanBegin, ID: 2, Type: event.SpanScene, Name: "main"})
				_ = w.WriteEvent(2*time.Second, event.KindOut, []byte("ready\r\n"))
				_ = w.Span(5*time.Second, event.Span{Op: event.SpanEnd, ID: 2})
				_ = w.WriteEvent(5*time.Second, event.KindExit, []byte{0})
			},
		)
		ed, _ := newTestEditor(t, Options{SrcPath: path, FPS: 10})
		if ed.Playhead() != 2*time.Second {
			t.Fatalf("initial playhead = %v, want 2s", ed.Playhead())
		}
		if ed.SelectedSpan() != 1 {
			t.Fatalf("initial selectedSpan = %d, want 1", ed.SelectedSpan())
		}

		ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyDown, Shift: true})
		if ed.Playhead() != 5*time.Second {
			t.Fatalf("after Shift+Down: playhead = %v, want 5s", ed.Playhead())
		}
		if ed.SelectedSpan() != 1 {
			t.Fatalf("after Shift+Down: selectedSpan = %d, want 1", ed.SelectedSpan())
		}
	})

	t.Run("no leading hidden span selects index 0", func(t *testing.T) {
		ed, _ := newTestEditor(t, Options{FPS: 10})
		if ed.Playhead() != 0 {
			t.Fatalf("initial playhead = %v, want 0", ed.Playhead())
		}
		if ed.SelectedSpan() != 0 {
			t.Fatalf("initial selectedSpan = %d, want 0", ed.SelectedSpan())
		}
	})

	t.Run("unspanned gap before first span falls back to index 0", func(t *testing.T) {
		path := writeTestRecording(t, "leading-gap.shot",
			head.Head{Cols: 40, Rows: 10},
			bin.WriterOptions{CoalesceTicks: 0},
			0o600,
			func(w *bin.Writer) {
				_ = w.WriteEvent(0, event.KindOut, []byte("pre\r\n"))
				_ = w.Span(2*time.Second, event.Span{Op: event.SpanBegin, ID: 1, Type: event.SpanScene, Name: "later"})
				_ = w.WriteEvent(2*time.Second, event.KindOut, []byte("main\r\n"))
				_ = w.Span(5*time.Second, event.Span{Op: event.SpanEnd, ID: 1})
				_ = w.WriteEvent(5*time.Second, event.KindExit, []byte{0})
			},
		)
		ed, _ := newTestEditor(t, Options{SrcPath: path, FPS: 10})
		if ed.Playhead() != 0 {
			t.Fatalf("initial playhead = %v, want 0", ed.Playhead())
		}
		if ed.SelectedSpan() != 0 {
			t.Fatalf("initial selectedSpan = %d, want 0", ed.SelectedSpan())
		}
	})

	t.Run("leading hidden span with unspanned gap selects first scene", func(t *testing.T) {
		path := writeTestRecording(t, "leading-hidden-gap.shot",
			head.Head{Cols: 40, Rows: 10},
			bin.WriterOptions{CoalesceTicks: 0},
			0o600,
			func(w *bin.Writer) {
				_ = w.Span(0, event.Span{Op: event.SpanBegin, ID: 1, Type: event.SpanHidden, Name: "intro"})
				_ = w.WriteEvent(0, event.KindOut, []byte("boot\r\n"))
				_ = w.Span(2*time.Second, event.Span{Op: event.SpanEnd, ID: 1})
				_ = w.WriteEvent(2*time.Second, event.KindOut, []byte("gap\r\n"))
				_ = w.Span(5*time.Second, event.Span{Op: event.SpanBegin, ID: 2, Type: event.SpanScene, Name: "main"})
				_ = w.WriteEvent(5*time.Second, event.KindOut, []byte("ready\r\n"))
				_ = w.Span(8*time.Second, event.Span{Op: event.SpanEnd, ID: 2})
				_ = w.WriteEvent(8*time.Second, event.KindExit, []byte{0})
			},
		)
		ed, _ := newTestEditor(t, Options{SrcPath: path, FPS: 10})
		if ed.Playhead() != 2*time.Second {
			t.Fatalf("initial playhead = %v, want 2s", ed.Playhead())
		}
		if ed.SelectedSpan() != 1 {
			t.Fatalf("initial selectedSpan = %d, want 1", ed.SelectedSpan())
		}
	})

	t.Run("all hidden spans selects -1", func(t *testing.T) {
		path := writeTestRecording(t, "all-hidden.shot",
			head.Head{Cols: 40, Rows: 10},
			bin.WriterOptions{CoalesceTicks: 0},
			0o600,
			func(w *bin.Writer) {
				_ = w.Span(0, event.Span{Op: event.SpanBegin, ID: 1, Type: event.SpanHidden, Name: "a"})
				_ = w.WriteEvent(0, event.KindOut, []byte("a\r\n"))
				_ = w.Span(2*time.Second, event.Span{Op: event.SpanEnd, ID: 1})
				_ = w.Span(2*time.Second, event.Span{Op: event.SpanBegin, ID: 2, Type: event.SpanHidden, Name: "b"})
				_ = w.WriteEvent(2*time.Second, event.KindOut, []byte("b\r\n"))
				_ = w.Span(5*time.Second, event.Span{Op: event.SpanEnd, ID: 2})
				_ = w.WriteEvent(5*time.Second, event.KindExit, []byte{0})
			},
		)
		ed, _ := newTestEditor(t, Options{SrcPath: path, FPS: 10})
		if ed.SelectedSpan() != -1 {
			t.Fatalf("initial selectedSpan = %d, want -1", ed.SelectedSpan())
		}
	})

	t.Run("no spans selects -1", func(t *testing.T) {
		path := writeTestRecording(t, "no-spans.shot",
			head.Head{Cols: 40, Rows: 10},
			bin.WriterOptions{CoalesceTicks: 0},
			0o600,
			func(w *bin.Writer) {
				_ = w.WriteEvent(0, event.KindOut, []byte("plain\r\n"))
				_ = w.WriteEvent(3*time.Second, event.KindExit, []byte{0})
			},
		)
		ed, _ := newTestEditor(t, Options{SrcPath: path, FPS: 10})
		if ed.SelectedSpan() != -1 {
			t.Fatalf("initial selectedSpan = %d, want -1", ed.SelectedSpan())
		}
	})
}

func TestMoveSelectedSpanSkipsHiddenWhenHiddenOff(t *testing.T) {
	t.Parallel()

	writeNestedHiddenFixture := func(t *testing.T) string {
		t.Helper()
		return writeTestRecording(t, "nested-hidden.shot",
			head.Head{Cols: 40, Rows: 10},
			bin.WriterOptions{CoalesceTicks: 0},
			0o600,
			func(w *bin.Writer) {
				_ = w.Span(0, event.Span{Op: event.SpanBegin, ID: 1, Type: event.SpanHidden, Name: "leading"})
				_ = w.WriteEvent(0, event.KindOut, []byte("lead\r\n"))
				_ = w.Span(2*time.Second, event.Span{Op: event.SpanEnd, ID: 1})

				_ = w.Span(2*time.Second, event.Span{Op: event.SpanBegin, ID: 2, Type: event.SpanScene, Name: "scene-a"})
				_ = w.WriteEvent(2*time.Second, event.KindOut, []byte("a-start\r\n"))
				_ = w.Span(3*time.Second, event.Span{Op: event.SpanBegin, ID: 3, Type: event.SpanHidden, Name: "nested"})
				_ = w.WriteEvent(3*time.Second, event.KindOut, []byte("secret\r\n"))
				_ = w.Span(4*time.Second, event.Span{Op: event.SpanEnd, ID: 3})
				_ = w.WriteEvent(5*time.Second, event.KindOut, []byte("a-end\r\n"))
				_ = w.Span(6*time.Second, event.Span{Op: event.SpanEnd, ID: 2})

				_ = w.Span(6*time.Second, event.Span{Op: event.SpanBegin, ID: 4, Type: event.SpanScene, Name: "scene-b"})
				_ = w.WriteEvent(6*time.Second, event.KindOut, []byte("b\r\n"))
				_ = w.Span(8*time.Second, event.Span{Op: event.SpanEnd, ID: 4})

				_ = w.Span(8*time.Second, event.Span{Op: event.SpanBegin, ID: 5, Type: event.SpanHidden, Name: "trailing"})
				_ = w.WriteEvent(8*time.Second, event.KindOut, []byte("trail\r\n"))
				_ = w.Span(10*time.Second, event.Span{Op: event.SpanEnd, ID: 5})
				_ = w.WriteEvent(10*time.Second, event.KindExit, []byte{0})
			},
		)
	}

	t.Run("showHidden false skips leading nested and trailing hidden spans", func(t *testing.T) {
		ed, _ := newTestEditor(t, Options{SrcPath: writeNestedHiddenFixture(t), FPS: 10})
		spans := ed.Doc().Spans
		if len(spans) != 5 {
			t.Fatalf("len(spans) = %d, want 5", len(spans))
		}
		if ed.showHidden {
			t.Fatal("expected showHidden=false by default")
		}
		// Initial selection is scene-a (index 1), skipping leading hidden.
		if ed.SelectedSpan() != 1 || spans[1].Name != "scene-a" {
			t.Fatalf("initial selectedSpan = %d (%q), want 1 (scene-a)", ed.SelectedSpan(), spans[ed.SelectedSpan()].Name)
		}
		if ed.Playhead() != spans[1].Start {
			t.Fatalf("initial playhead = %v, want %v", ed.Playhead(), spans[1].Start)
		}

		// Up from scene-a must stay on scene-a (does not enter leading hidden).
		ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyUp})
		if ed.SelectedSpan() != 1 || ed.Playhead() != spans[1].Start {
			t.Fatalf("after Up from scene-a: selectedSpan=%d playhead=%v, want 1/%v", ed.SelectedSpan(), ed.Playhead(), spans[1].Start)
		}

		// Down from scene-a must skip nested hidden (index 2) and land on scene-b (index 3).
		ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyDown})
		if ed.SelectedSpan() != 3 || ed.Playhead() != spans[3].Start {
			t.Fatalf("after Down from scene-a: selectedSpan=%d playhead=%v, want 3/%v", ed.SelectedSpan(), ed.Playhead(), spans[3].Start)
		}

		// Down from scene-b must stay on scene-b (does not enter trailing hidden).
		ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyDown})
		if ed.SelectedSpan() != 3 || ed.Playhead() != spans[3].Start {
			t.Fatalf("after Down from scene-b: selectedSpan=%d playhead=%v, want 3/%v", ed.SelectedSpan(), ed.Playhead(), spans[3].Start)
		}

		// Up from scene-b skips nested hidden and lands back on scene-a.
		ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyUp})
		if ed.SelectedSpan() != 1 || ed.Playhead() != spans[1].Start {
			t.Fatalf("after Up from scene-b: selectedSpan=%d playhead=%v, want 1/%v", ed.SelectedSpan(), ed.Playhead(), spans[1].Start)
		}
	})

	t.Run("showHidden true visits every span including hidden", func(t *testing.T) {
		ed, _ := newTestEditor(t, Options{SrcPath: writeNestedHiddenFixture(t), FPS: 10})
		spans := ed.Doc().Spans
		if len(spans) != 5 {
			t.Fatalf("len(spans) = %d, want 5", len(spans))
		}
		ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyRune, Rune: 'v'}) // showHidden = true
		if !ed.showHidden {
			t.Fatal("expected showHidden=true after 'v'")
		}

		// Up from scene-a lands on leading hidden (index 0).
		ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyUp})
		if ed.SelectedSpan() != 0 || ed.Playhead() != spans[0].Start {
			t.Fatalf("after Up from scene-a: selectedSpan=%d playhead=%v, want 0/%v", ed.SelectedSpan(), ed.Playhead(), spans[0].Start)
		}

		// Down steps through every span in order: 1, 2, 3, 4.
		for want := 1; want < len(spans); want++ {
			ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyDown})
			if ed.SelectedSpan() != want || ed.Playhead() != spans[want].Start {
				t.Fatalf("step %d: selectedSpan=%d playhead=%v, want %d/%v", want, ed.SelectedSpan(), ed.Playhead(), want, spans[want].Start)
			}
		}
	})

	t.Run("all-hidden doc with showHidden false does not move or panic", func(t *testing.T) {
		path := writeTestRecording(t, "all-hidden.shot",
			head.Head{Cols: 40, Rows: 10},
			bin.WriterOptions{CoalesceTicks: 0},
			0o600,
			func(w *bin.Writer) {
				_ = w.Span(0, event.Span{Op: event.SpanBegin, ID: 1, Type: event.SpanHidden, Name: "h1"})
				_ = w.WriteEvent(0, event.KindOut, []byte("one\r\n"))
				_ = w.Span(2*time.Second, event.Span{Op: event.SpanEnd, ID: 1})
				_ = w.Span(2*time.Second, event.Span{Op: event.SpanBegin, ID: 2, Type: event.SpanHidden, Name: "h2"})
				_ = w.WriteEvent(2*time.Second, event.KindOut, []byte("two\r\n"))
				_ = w.Span(4*time.Second, event.Span{Op: event.SpanEnd, ID: 2})
				_ = w.WriteEvent(4*time.Second, event.KindExit, []byte{0})
			},
		)
		ed, _ := newTestEditor(t, Options{SrcPath: path, FPS: 10})
		startSel := ed.SelectedSpan()
		startPlayhead := ed.Playhead()

		ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyDown})
		ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyUp})
		if ed.SelectedSpan() != startSel || ed.Playhead() != startPlayhead {
			t.Fatalf("all-hidden nav moved: selectedSpan=%d playhead=%v, want %d/%v", ed.SelectedSpan(), ed.Playhead(), startSel, startPlayhead)
		}

		ed.selectedSpan = -1
		ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyDown})
		ed.HandleKey(InputEvent{Kind: InputKey, Key: KeyUp})
		if ed.SelectedSpan() != -1 || ed.Playhead() != startPlayhead {
			t.Fatalf("all-hidden nav from -1 moved: selectedSpan=%d playhead=%v, want -1/%v", ed.SelectedSpan(), ed.Playhead(), startPlayhead)
		}
	})
}
