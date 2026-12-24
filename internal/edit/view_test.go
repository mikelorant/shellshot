package edit

import (
	"math"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/mikelorant/shellshot/internal/recording/bin/event"
	"github.com/mikelorant/shellshot/internal/recording/spans"
)

func sampleDoc() *Doc {
	dur := 14300 * time.Millisecond
	found := []spans.Span{
		{ID: 1, Type: event.SpanScene, Name: "setup", Start: 0, End: 4200 * time.Millisecond},
		{ID: 2, Type: event.SpanScene, Name: "table", Start: 4200 * time.Millisecond, End: 10000 * time.Millisecond},
		{ID: 3, Type: event.SpanHidden, Name: "redact", Start: 6000 * time.Millisecond, End: 7400 * time.Millisecond},
		{ID: 4, Type: event.SpanScene, Name: "summary", Start: 10000 * time.Millisecond, End: dur},
	}
	d := NewDoc(dur, nil, Trim{In: 500 * time.Millisecond, Out: 13600 * time.Millisecond}, found)
	d.MarkSaved()
	return d
}

func sampleState(doc *Doc) ViewState {
	return ViewState{
		FileName:     "demo.shot",
		Doc:          doc,
		Playhead:     6500 * time.Millisecond,
		Playing:      true,
		Speed:        1,
		Loop:         true,
		ShowHidden:   false,
		Zoom:         1,
		ViewStart:    0,
		ViewEnd:      doc.Duration,
		Selection:    Selection{HasSel: true, SelStart: 2 * time.Second, SelEnd: 3500 * time.Millisecond},
		SelectedSpan: 1,
		GraphicsMode: "Kitty",
		CanUndo:      true,
		SrcCols:      80,
		SrcRows:      24,
	}
}

func TestRenderChromeStandard120x36(t *testing.T) {
	doc := sampleDoc()
	st := sampleState(doc)
	layout := ComputeLayout(120, 36, false)

	out, hits := RenderChrome(layout, st)
	assertSyncWrapped(t, out)
	assertHitsInBounds(t, hits, layout.Cols, layout.Rows)

	plain := ansi.Strip(out)
	for _, want := range []string{
		"demo.shot",
		"120×36",
		"80×24 src",
		"Save ^S",
		"Preview (Kitty",
		"● KITTY GFX",
		"Spans (4)",
		"setup",
		"table",
		"redact",
		"summary",
		"⏸ Pause",
		"1×",
		"↻ Loop ON",
		"Show Hidden: OFF",
		"[h] Hide sel",
		"[u] Unhide",
		"Timeline (zoom 1.0x",
		"SCENE",
		"HIDDEN",
		"● ACTIVE",
		"h Hide",
		"u Unhide",
		"x Split",
		"kept:",
	} {
		if !strings.Contains(plain, want) {
			t.Errorf("standard render missing %q", want)
		}
	}

	// Ensure all key interactive button IDs are present.
	foundBtns := make(map[ButtonID]bool)
	for _, hr := range hits {
		if hr.Kind == HitButton {
			foundBtns[hr.Button] = true
		}
	}
	for _, btn := range []ButtonID{
		BtnSave, BtnPrev, BtnStepBack, BtnPlay, BtnStepFwd, BtnNext,
		BtnSpeed, BtnLoop, BtnShowHidden, BtnHideSel, BtnUnhide,
	} {
		if !foundBtns[btn] {
			t.Errorf("missing HitButton for %v", btn)
		}
	}

	// Trim handles, playhead, hidden span, scene span, and span rows must exist.
	foundKinds := make(map[HitKind]bool)
	for _, hr := range hits {
		foundKinds[hr.Kind] = true
	}
	for _, kind := range []HitKind{
		HitViewport, HitRuler, HitTrack, HitTrimIn, HitTrimOut, HitPlayhead,
		HitSpanHidden, HitSpanScene, HitSpanRow,
	} {
		if !foundKinds[kind] {
			t.Errorf("missing HitKind %v", kind)
		}
	}

	// PreviewInner must remain untouched so Kitty image placement is preserved.
	assertPreviewInnerUntouched(t, out, layout.PreviewInner)
}

func TestRenderChromeCompact80x24(t *testing.T) {
	doc := sampleDoc()
	st := sampleState(doc)
	st.GraphicsMode = "TEXT"
	layout := ComputeLayout(80, 24, false)

	out, hits := RenderChrome(layout, st)
	assertSyncWrapped(t, out)
	assertHitsInBounds(t, hits, layout.Cols, layout.Rows)

	plain := ansi.Strip(out)
	for _, want := range []string{
		"demo.shot",
		"TEXT PREVIEW",
		"[L] list (4)",
		"Save ^S",
		"table",
	} {
		if !strings.Contains(plain, want) {
			t.Errorf("compact render missing %q", want)
		}
	}
	hasToggle := false
	for _, hr := range hits {
		if hr.Kind == HitButton && hr.Button == BtnToggleList {
			hasToggle = true
			break
		}
	}
	if !hasToggle {
		t.Error("expected BtnToggleList hit region in compact mode")
	}
	assertPreviewInnerUntouched(t, out, layout.PreviewInner)

	// Open drawer exposes span rows inside the overlay panel.
	drawerLayout := ComputeLayout(80, 24, true)
	st.DrawerOpen = true
	drawerOut, drawerHits := RenderChrome(drawerLayout, st)
	assertSyncWrapped(t, drawerOut)
	assertHitsInBounds(t, drawerHits, drawerLayout.Cols, drawerLayout.Rows)
	hasRow := false
	for _, hr := range drawerHits {
		if hr.Kind == HitSpanRow {
			hasRow = true
			break
		}
	}
	if !hasRow {
		t.Error("expected HitSpanRow when compact drawer is open")
	}
}

func TestRenderChromeTooSmall50x15(t *testing.T) {
	doc := sampleDoc()
	layout := ComputeLayout(50, 15, false)
	out, hits := RenderChrome(layout, sampleState(doc))
	assertSyncWrapped(t, out)
	if len(hits) != 0 {
		t.Fatalf("expected no hit regions in too-small mode, got %d", len(hits))
	}
	plain := ansi.Strip(out)
	if !strings.Contains(plain, "Terminal too small") {
		t.Fatalf("expected too-small warning, got %q", plain)
	}
}

func TestRenderChromeDirtyDotAndDurationDelta(t *testing.T) {
	doc := sampleDoc()
	layout := ComputeLayout(120, 36, false)

	cleanOut, _ := RenderChrome(layout, sampleState(doc))
	cleanPlain := ansi.Strip(cleanOut)
	if strings.Contains(cleanPlain, "demo.shot ●") {
		t.Fatal("clean doc must not display dirty dot")
	}
	wantDelta := formatShortDuration(doc.Duration) + " → " + formatShortDuration(doc.KeptDuration())
	if !strings.Contains(cleanPlain, wantDelta) {
		t.Fatalf("expected duration delta %q in header", wantDelta)
	}

	doc.Rev++
	dirtyOut, _ := RenderChrome(layout, sampleState(doc))
	if !strings.Contains(ansi.Strip(dirtyOut), "demo.shot ●") {
		t.Fatal("dirty doc must display dirty dot")
	}
}

func TestRenderChromePromptsAndHelpModal(t *testing.T) {
	doc := sampleDoc()
	layout := ComputeLayout(120, 36, false)

	st := sampleState(doc)
	st.QuitPrompt = true
	out, hits := RenderChrome(layout, st)
	assertHitsInBounds(t, hits, layout.Cols, layout.Rows)
	if !strings.Contains(ansi.Strip(out), "Save & quit") {
		t.Fatal("expected quit prompt text")
	}

	st = sampleState(doc)
	st.RenamePrompt = RenamePrompt{Active: true, Input: "intro-scene"}
	out, hits = RenderChrome(layout, st)
	assertHitsInBounds(t, hits, layout.Cols, layout.Rows)
	plain := ansi.Strip(out)
	if !strings.Contains(plain, "Rename span: intro-scene") {
		t.Fatal("expected rename prompt input text")
	}

	st = sampleState(doc)
	st.HelpOpen = true
	out, hits = RenderChrome(layout, st)
	assertHitsInBounds(t, hits, layout.Cols, layout.Rows)
	plain = ansi.Strip(out)
	if !strings.Contains(plain, "Keyboard Shortcuts") || !strings.Contains(plain, "Press ? or Esc to close") {
		t.Fatal("expected help modal contents")
	}
}

func TestRenderChromeHandlesNilDocAndZeroDuration(t *testing.T) {
	layout := ComputeLayout(80, 24, false)
	out, hits := RenderChrome(layout, ViewState{FileName: "empty.shot"})
	assertSyncWrapped(t, out)
	assertHitsInBounds(t, hits, layout.Cols, layout.Rows)
	if !strings.Contains(ansi.Strip(out), "empty.shot") {
		t.Fatal("expected filename in empty-doc render")
	}
}

func TestRenderChromeTruecolorAndRoundedBorders(t *testing.T) {
	doc := sampleDoc()
	layout := ComputeLayout(120, 36, false)

	cases := []struct {
		mode     string
		wantPill string
	}{
		{"Kitty", "● KITTY GFX"},
		{"halfblock", "● HALFBLOCK"},
		{"TEXT", "● TEXT PREVIEW"},
	}

	for _, tc := range cases {
		st := sampleState(doc)
		st.GraphicsMode = tc.mode
		st.HelpOpen = false
		out, _ := RenderChrome(layout, st)

		// Verify 24-bit truecolor sequences for key Catppuccin surfaces/accents.
		for _, code := range []string{
			"\x1b[48;2;15;17;23m",    // #0f1117 canvas
			"\x1b[48;2;22;25;34m",    // #161922 bar
			"\x1b[48;2;19;22;32m",    // #131620 panel
			"\x1b[48;2;137;180;250m", // #89b4fa primary button
			"\x1b[38;2;137;180;250m", // #89b4fa blue
			"\x1b[38;2;166;227;161m", // #a6e3a1 green
			"\x1b[38;2;243;139;168m", // #f38ba8 red/pink
			"\x1b[38;2;249;226;175m", // #f9e2af yellow
		} {
			if !strings.Contains(out, code) {
				t.Errorf("mode %q missing truecolor sequence %q", tc.mode, code)
			}
		}

		plain := ansi.Strip(out)
		if !strings.Contains(plain, tc.wantPill) {
			t.Errorf("mode %q missing protocol pill %q", tc.mode, tc.wantPill)
		}

		grid := renderVirtualGrid(out, layout.Cols, layout.Rows, ' ')
		for _, box := range []struct {
			name string
			r    Rect
		}{
			{"PreviewOuter", layout.PreviewOuter},
			{"SpansPanel", layout.SpansPanel},
			{"Timeline", layout.Timeline},
		} {
			assertRoundedBox(t, grid, box.name, box.r)
		}

		// Help modal must also use rounded corners when open.
		st.HelpOpen = true
		helpOut, _ := RenderChrome(layout, st)
		helpGrid := renderVirtualGrid(helpOut, layout.Cols, layout.Rows, ' ')
		w := min(layout.Cols-2, 68)
		h := min(layout.Rows-2, 10)
		helpRect := Rect{X: (layout.Cols - w) / 2, Y: (layout.Rows - h) / 2, W: w, H: h}
		assertRoundedBox(t, helpGrid, "HelpModal", helpRect)
	}
}

func TestRenderChromeActivityGraph(t *testing.T) {
	doc := sampleDoc()
	layout := ComputeLayout(120, 36, false)

	// Exact-width activity waveform covering [0, 1].
	act := make([]float64, layout.Track.W)
	for i := range act {
		act[i] = float64(i) / float64(max(1, len(act)-1))
	}
	st := sampleState(doc)
	st.Activity = act
	out, _ := RenderChrome(layout, st)
	grid := renderVirtualGrid(out, layout.Cols, layout.Rows, ' ')

	foundBlocks := false
	for y := layout.Track.Y; y < layout.Track.Y+layout.Track.H; y++ {
		for x := layout.Track.X; x < layout.Track.X+layout.Track.W; x++ {
			r := grid[y][x]
			if r >= '▁' && r <= '█' {
				foundBlocks = true
				break
			}
		}
	}
	if !foundBlocks {
		t.Fatal("expected eighth-block activity glyphs in Track when Activity is populated")
	}

	// Resampling, NaN, Inf, and out-of-range values must not panic.
	st.Activity = []float64{-0.5, math.NaN(), math.Inf(1), 0.25, 0.75, 1.8}
	outResampled, hits := RenderChrome(layout, st)
	assertSyncWrapped(t, outResampled)
	assertHitsInBounds(t, hits, layout.Cols, layout.Rows)

	// Nil Activity must still render cleanly in both standard and compact modes.
	st.Activity = nil
	outNil, _ := RenderChrome(layout, st)
	assertSyncWrapped(t, outNil)

	compact := ComputeLayout(80, 24, false)
	stCompact := sampleState(doc)
	stCompact.Activity = []float64{0.1, 0.4, 0.9, 0.6, 0.2, 0.8}
	outCompact, compactHits := RenderChrome(compact, stCompact)
	assertSyncWrapped(t, outCompact)
	assertHitsInBounds(t, compactHits, compact.Cols, compact.Rows)
}

func TestRenderChromeClearsStaleTrackInterior(t *testing.T) {
	doc := sampleDoc()
	for _, tc := range []struct {
		name   string
		cols   int
		rows   int
		drawer bool
	}{
		{"standard 120x36", 120, 36, false},
		{"compact 80x24", 80, 24, false},
		{"compact 80x24 drawer", 80, 24, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			layout := ComputeLayout(tc.cols, tc.rows, tc.drawer)
			st := sampleState(doc)
			st.Activity = nil
			out, _ := RenderChrome(layout, st)

			// Seed every screen cell with stale '│' before applying frame output.
			grid := renderVirtualGrid(out, layout.Cols, layout.Rows, '│')

			checkNoStale := func(name string, r Rect, skipOverlay bool) {
				if r.Empty() {
					return
				}
				for y := r.Y; y < r.Y+r.H; y++ {
					for x := r.X; x < r.X+r.W; x++ {
						if skipOverlay && layout.DrawerOpen && layout.SpansPanel.Contains(x, y) {
							continue
						}
						if grid[y][x] == '│' {
							t.Errorf("stale '│' left inside %s at (%d,%d)", name, x, y)
						}
					}
				}
			}

			checkNoStale("Header", layout.Header, false)
			checkNoStale("Transport", layout.Transport, true)
			checkNoStale("Ruler", layout.Ruler, true)
			checkNoStale("Track", layout.Track, true)
			checkNoStale("SceneLane", layout.SceneLane, true)
			checkNoStale("ActionStrip", layout.ActionStrip, true)
			checkNoStale("SpanStrip", layout.SpanStrip, false)
			checkNoStale("Footer", layout.Footer, false)
			checkNoStale("Status", layout.Status, false)

			// SpansPanel interior must also be cleared (excluding col innerX where nested connector lives).
			if !layout.SpansPanel.Empty() && layout.SpansPanel.W > 3 && layout.SpansPanel.H > 2 {
				inner := Rect{
					X: layout.SpansPanel.X + 2,
					Y: layout.SpansPanel.Y + 1,
					W: layout.SpansPanel.W - 3,
					H: layout.SpansPanel.H - 2,
				}
				checkNoStale("SpansPanel interior", inner, false)
			}

			// PreviewInner must remain untouched when drawer is closed.
			if !tc.drawer {
				for y := layout.PreviewInner.Y; y < layout.PreviewInner.Y+layout.PreviewInner.H; y++ {
					for x := layout.PreviewInner.X; x < layout.PreviewInner.X+layout.PreviewInner.W; x++ {
						if grid[y][x] != '│' {
							t.Fatalf("PreviewInner unexpectedly modified at (%d,%d): got %q", x, y, grid[y][x])
						}
					}
				}
			}
		})
	}
}

func TestRenderChromeShowHiddenAndDirtySave(t *testing.T) {
	doc := sampleDoc()
	doc.Rev++ // mark dirty
	st := sampleState(doc)
	st.ShowHidden = true
	st.Speed = 2
	st.Loop = false
	layout := ComputeLayout(120, 36, false)

	out, _ := RenderChrome(layout, st)
	plain := ansi.Strip(out)
	for _, want := range []string{
		"● UNSAVED",
		"Show Hidden: ON",
		"↻ Loop OFF",
		"2×",
	} {
		if !strings.Contains(plain, want) {
			t.Errorf("missing %q in dirty/show-hidden render", want)
		}
	}
	if !strings.Contains(out, "\x1b[48;2;166;227;161m") {
		t.Error("expected green highlight background on Save ^S pill when dirty")
	}
}

func TestRenderChromeRulerMarks(t *testing.T) {
	doc := sampleDoc()
	st := sampleState(doc)
	layout := ComputeLayout(120, 36, false)
	st.ViewStart = 2 * time.Second
	st.ViewEnd = 8 * time.Second
	// In [2s, 8s] across ~118 cols, 500ms labels land on half-seconds; 3.25s is
	// strictly between labels and 2s sits on a label.
	st.Marks = []Mark{
		{At: 500 * time.Millisecond, Label: "before"},
		{At: 2 * time.Second, Label: "on-label"},
		{At: 3250 * time.Millisecond, Label: "mid"},
		{At: 10 * time.Second, Label: "after"},
	}

	out, _ := RenderChrome(layout, st)
	grid := renderVirtualGrid(out, layout.Cols, layout.Rows, ' ')
	assertRoundedBox(t, grid, "Timeline", layout.Timeline)

	// In-range non-label mark must appear at its mapped column.
	wantCol := TimeToCol(3250*time.Millisecond, layout.Ruler, st.ViewStart, st.ViewEnd)
	if got := grid[layout.Ruler.Y][wantCol]; got != '◆' {
		t.Errorf("ruler cell at 3.25s (col %d) = %q, want '◆'", wantCol, got)
	}
	// Label at 2s must remain readable (not overwritten by '◆').
	labelCol := TimeToCol(2*time.Second, layout.Ruler, st.ViewStart, st.ViewEnd)
	if got := grid[layout.Ruler.Y][labelCol]; got != '2' {
		t.Errorf("ruler label at 2s (col %d) = %q, want '2'", labelCol, got)
	}
	// Exactly one diamond should be rendered (out-of-range marks omitted, label preserved).
	diamonds := 0
	for x := layout.Ruler.X; x < layout.Ruler.X+layout.Ruler.W; x++ {
		if grid[layout.Ruler.Y][x] == '◆' {
			diamonds++
		}
	}
	if diamonds != 1 {
		t.Errorf("ruler diamond count = %d, want 1", diamonds)
	}
	// Mark must be styled in cyan (#7dcfff).
	if !strings.Contains(out, fgCyan+"◆") {
		t.Error("expected cyan foreground styling on ruler mark indicator '◆'")
	}
}

func TestRenderChromeInfoOverlay(t *testing.T) {
	doc := sampleDoc()
	st := sampleState(doc)
	st.Marks = []Mark{
		{At: 1 * time.Second, Label: "m1"},
		{At: 5 * time.Second, Label: "m2"},
	}
	layout := ComputeLayout(120, 36, false)

	// Closed: PreviewInner must remain untouched.
	outClosed, _ := RenderChrome(layout, st)
	gridClosed := renderVirtualGrid(outClosed, layout.Cols, layout.Rows, '·')
	for y := layout.PreviewInner.Y; y < layout.PreviewInner.Y+layout.PreviewInner.H; y++ {
		for x := layout.PreviewInner.X; x < layout.PreviewInner.X+layout.PreviewInner.W; x++ {
			if gridClosed[y][x] != '·' {
				t.Fatalf("PreviewInner modified with InfoOpen=false at (%d,%d): %q", x, y, gridClosed[y][x])
			}
		}
	}

	// Open: modal displays recording metadata centered inside PreviewInner.
	st.InfoOpen = true
	outOpen, _ := RenderChrome(layout, st)
	assertSyncWrapped(t, outOpen)
	plain := ansi.Strip(outOpen)
	for _, want := range []string{
		"Recording Info",
		"demo.shot",
		formatShortDuration(doc.Duration),
		formatShortDuration(doc.KeptDuration()),
		"80×24",
		"Kitty",
		formatClock(doc.Trim.In),
		formatClock(doc.Trim.EffectiveOut(doc.Duration)),
		"3 scenes · 1 hidden · 2 marks",
		"Esc or click to close",
	} {
		if !strings.Contains(plain, want) {
			t.Errorf("InfoOpen modal missing %q", want)
		}
	}
	// Verify modal rounded box sits inside PreviewInner.
	gridOpen := renderVirtualGrid(outOpen, layout.Cols, layout.Rows, ' ')
	foundBox := false
	for y := layout.PreviewInner.Y; y < layout.PreviewInner.Y+layout.PreviewInner.H; y++ {
		for x := layout.PreviewInner.X; x < layout.PreviewInner.X+layout.PreviewInner.W; x++ {
			if gridOpen[y][x] == '╭' {
				foundBox = true
			}
		}
	}
	if !foundBox {
		t.Error("expected rounded Recording Info modal box inside PreviewInner")
	}

	// HelpOpen takes precedence over InfoOpen.
	st.HelpOpen = true
	outBoth, _ := RenderChrome(layout, st)
	plainBoth := ansi.Strip(outBoth)
	if !strings.Contains(plainBoth, "Keyboard Shortcuts") {
		t.Error("expected HelpOpen to render Keyboard Shortcuts when both HelpOpen and InfoOpen are true")
	}
	if strings.Contains(plainBoth, "Recording Info") {
		t.Error("expected HelpOpen to take precedence over Recording Info")
	}
}

func assertRoundedBox(t *testing.T, grid [][]rune, name string, r Rect) {
	t.Helper()
	if r.W < 2 || r.H < 2 {
		return
	}
	if got := grid[r.Y][r.X]; got != '╭' {
		t.Errorf("%s top-left = %q, want '╭'", name, got)
	}
	if got := grid[r.Y][r.X+r.W-1]; got != '╮' {
		t.Errorf("%s top-right = %q, want '╮'", name, got)
	}
	if got := grid[r.Y+r.H-1][r.X]; got != '╰' {
		t.Errorf("%s bottom-left = %q, want '╰'", name, got)
	}
	if got := grid[r.Y+r.H-1][r.X+r.W-1]; got != '╯' {
		t.Errorf("%s bottom-right = %q, want '╯'", name, got)
	}
}

// renderVirtualGrid applies ANSI cursor moves and printable runes onto a
// cols×rows cell grid initialized with seed.
func renderVirtualGrid(out string, cols, rows int, seed rune) [][]rune {
	grid := make([][]rune, rows)
	for y := range grid {
		grid[y] = make([]rune, cols)
		for x := range grid[y] {
			grid[y][x] = seed
		}
	}
	r, c := 0, 0
	i := 0
	for i < len(out) {
		if out[i] == 0x1b && i+1 < len(out) && out[i+1] == '[' {
			j := i + 2
			for j < len(out) && (out[j] < 0x40 || out[j] > 0x7e) {
				j++
			}
			if j < len(out) {
				cmd := out[j]
				params := out[i+2 : j]
				if cmd == 'H' {
					parts := strings.Split(params, ";")
					if len(parts) == 2 {
						rr, err1 := strconv.Atoi(parts[0])
						cc, err2 := strconv.Atoi(parts[1])
						if err1 == nil && err2 == nil {
							r, c = rr-1, cc-1
						}
					}
				}
				i = j + 1
				continue
			}
		}
		rn := []rune(out[i:])
		ch := rn[0]
		size := len(string(ch))
		w := ansi.StringWidth(string(ch))
		if r >= 0 && r < rows && c >= 0 && c < cols {
			grid[r][c] = ch
			if w == 2 && c+1 < cols {
				grid[r][c+1] = 0
			}
		}
		c += w
		i += size
	}
	return grid
}

func assertSyncWrapped(t *testing.T, s string) {
	t.Helper()
	if !strings.HasPrefix(s, syncBegin) {
		t.Error("output missing synchronized-update begin sequence")
	}
	if !strings.HasSuffix(s, syncEnd) {
		t.Error("output missing synchronized-update end sequence")
	}
}

func assertHitsInBounds(t *testing.T, hits []HitRegion, cols, rows int) {
	t.Helper()
	for i, hr := range hits {
		if hr.Rect.Empty() {
			t.Errorf("hit[%d] (%v) has empty rect", i, hr.Kind)
			continue
		}
		if hr.Rect.X < 0 || hr.Rect.Y < 0 || hr.Rect.X+hr.Rect.W > cols || hr.Rect.Y+hr.Rect.H > rows {
			t.Errorf("hit[%d] (%v btn=%v) out of bounds %dx%d: %+v", i, hr.Kind, hr.Button, cols, rows, hr.Rect)
		}
	}
}

// assertPreviewInnerUntouched checks that no CSI cursor-position move targets a
// cell strictly inside PreviewInner.
func assertPreviewInnerUntouched(t *testing.T, out string, inner Rect) {
	t.Helper()
	rest := out
	for {
		idx := strings.Index(rest, "\x1b[")
		if idx < 0 {
			break
		}
		rest = rest[idx+2:]
		hIdx := strings.IndexByte(rest, 'H')
		if hIdx < 0 || hIdx > 12 {
			continue
		}
		coord := rest[:hIdx]
		parts := strings.Split(coord, ";")
		if len(parts) != 2 {
			continue
		}
		row1, err := strconv.Atoi(parts[0])
		if err != nil {
			continue
		}
		col1, err := strconv.Atoi(parts[1])
		if err != nil {
			continue
		}
		if inner.Contains(col1-1, row1-1) {
			t.Fatalf("cursor moved inside PreviewInner %+v at (%d,%d)", inner, col1-1, row1-1)
		}
	}
}

func TestRenderSpanStripPrefixWidth(t *testing.T) {
	span := SpanItem{Type: event.SpanScene, Name: "setup", Start: 0, End: 4 * time.Second}
	spans := []SpanItem{span}
	btnLabel := " [L] list (1) "
	btnW := ansi.StringWidth(btnLabel)
	badge := " SCENE "
	rest := " setup 0:00.0–0:04.0"
	// Exact width WITHOUT the 2-column "▸ " prefix: must fall back to compact summary.
	tightW := ansi.StringWidth(badge) + ansi.StringWidth(rest) + btnW + 3
	// Exact width WITH the 2-column "▸ " prefix: fits the badged form.
	fitW := tightW + 2

	for _, tc := range []struct {
		name      string
		width     int
		wantBadge bool
	}{
		{name: "without prefix margin falls back to compact summary", width: tightW, wantBadge: false},
		{name: "with prefix margin renders badge", width: fitW, wantBadge: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			layout := Layout{SpanStrip: Rect{X: 0, Y: 0, W: tc.width, H: 1}, Cols: tc.width, Rows: 1}
			st := ViewState{SelectedSpan: 0}
			var b strings.Builder
			var hits HitMap
			renderSpanStrip(&b, layout, st, spans, &hits)
			out := b.String()

			hasBadge := strings.Contains(ansi.Strip(out), badge)
			if hasBadge != tc.wantBadge {
				t.Fatalf("hasBadge = %v, want %v (plain=%q)", hasBadge, tc.wantBadge, ansi.Strip(out))
			}

			grid := renderVirtualGrid(out, tc.width, 1, '?')
			row := string(grid[0])
			btnX := tc.width - btnW - 1
			if got := string(grid[0][btnX : btnX+btnW]); got != btnLabel {
				t.Fatalf("list pill overwritten: got %q, want %q (row=%q)", got, btnLabel, row)
			}
			if grid[0][btnX-1] != ' ' {
				t.Fatalf("expected blank separator before list pill at col %d, got %q (row=%q)", btnX-1, grid[0][btnX-1], row)
			}
		})
	}
}

func assertNoBoldAt(t *testing.T, out, target string) {
	t.Helper()
	bold := false
	var plain strings.Builder
	boldAt := make([]bool, 0, len(out))
	for i := 0; i < len(out); {
		if out[i] == 0x1b && i+1 < len(out) && out[i+1] == '[' {
			j := i + 2
			for j < len(out) && (out[j] < 0x40 || out[j] > 0x7e) {
				j++
			}
			if j < len(out) {
				if out[j] == 'm' {
					params := out[i+2 : j]
					if params == "" || params == "0" {
						bold = false
					} else {
						parts := strings.Split(params, ";")
						for k := 0; k < len(parts); k++ {
							switch parts[k] {
							case "0", "22":
								bold = false
							case "1":
								bold = true
							case "38", "48":
								if k+1 < len(parts) && parts[k+1] == "2" {
									k += 4
								} else if k+1 < len(parts) && parts[k+1] == "5" {
									k += 2
								}
							}
						}
					}
				}
				i = j + 1
				continue
			}
		}
		plain.WriteByte(out[i])
		boldAt = append(boldAt, bold)
		i++
	}
	p := plain.String()
	idx := strings.Index(p, target)
	if idx < 0 {
		t.Fatalf("target %q not found in output %q", target, p)
	}
	for i := idx; i < idx+len(target); i++ {
		if boldAt[i] {
			t.Fatalf("unexpected SGR bold bleed in %q at byte %d (%q)", target, i-idx, string(p[i]))
		}
	}
}

func TestRenderHeaderSavePillNoBoldBleed(t *testing.T) {
	doc := sampleDoc()
	st := sampleState(doc)
	st.FileName = "very-long-recording-filename.shot"
	layout := Layout{Header: Rect{X: 0, Y: 0, W: 36, H: 1}, Cols: 36, Rows: 1}

	var b strings.Builder
	var hits HitMap
	renderHeader(&b, layout, st, doc.Duration, doc.KeptDuration(), &hits)
	assertNoBoldAt(t, b.String(), " Save ^S ")
}

func TestRenderSpansPanelCompactCardDurResetAndSplitHint(t *testing.T) {
	doc := sampleDoc()
	st := sampleState(doc)
	st.SelectedSpan = 0
	st.FocusSpans = true
	_, _, _, _, spans := docSnapshot(doc)
	// Height 8 with 4 spans forces 1-row cards while leaving footer visible.
	layout := Layout{SpansPanel: Rect{X: 0, Y: 0, W: 38, H: 8}, Cols: 38, Rows: 8}

	var b strings.Builder
	var hits HitMap
	renderSpansPanel(&b, layout, st, spans, &hits)
	out := b.String()

	assertNoBoldAt(t, out, "4.2s ")

	plain := ansi.Strip(out)
	if !strings.Contains(plain, "x Split") {
		t.Fatalf("expected non-pill 'x Split' hint in footer, got %q", plain)
	}
	if strings.Contains(plain, " x Split ") {
		t.Fatalf("expected 'x Split' without pill padding, got %q", plain)
	}
	if strings.Contains(out, bgPill+fgMuted+" x Split ") {
		t.Fatal("expected 'x Split' not to be styled as a pill")
	}
	if !strings.Contains(out, bgPanel+fgDim+"x Split"+ansiReset) {
		t.Fatal("expected 'x Split' to use subtle non-pill bgPanel+fgDim styling")
	}
}

func TestRenderRulerExtremeViewEnd(t *testing.T) {
	ruler := Rect{X: 0, Y: 0, W: 60, H: 1}
	var b strings.Builder
	renderRuler(&b, ruler, math.MaxInt64-10*time.Minute, math.MaxInt64, nil)
	out := b.String()
	if got := ansi.StringWidth(ansi.Strip(out)); got != ruler.W {
		t.Fatalf("renderRuler width = %d, want %d", got, ruler.W)
	}
}

func TestRenderTrackTrimHandlesHalfBlocks(t *testing.T) {
	doc := sampleDoc()
	st := sampleState(doc)
	layout := ComputeLayout(120, 36, false)
	if layout.Track.H < 3 {
		t.Fatalf("expected multi-row track, got H=%d", layout.Track.H)
	}

	out, hits := RenderChrome(layout, st)
	grid := renderVirtualGrid(out, layout.Cols, layout.Rows, ' ')

	inCol := TimeToCol(doc.Trim.In, layout.Track, st.ViewStart, st.ViewEnd)
	outCol := TimeToCol(doc.Trim.EffectiveOut(doc.Duration), layout.Track, st.ViewStart, st.ViewEnd)
	playCol := TimeToCol(st.Playhead, layout.Track, st.ViewStart, st.ViewEnd)
	if inCol == playCol || outCol == playCol || inCol == outCol {
		t.Fatalf("expected distinct handle/playhead columns, got in=%d out=%d play=%d", inCol, outCol, playCol)
	}

	for y := layout.Track.Y; y < layout.Track.Y+layout.Track.H; y++ {
		if got := grid[y][inCol]; got != '▐' {
			t.Errorf("track row %d Trim In col %d = %q, want '▐'", y-layout.Track.Y, inCol, got)
		}
		if got := grid[y][outCol]; got != '▌' {
			t.Errorf("track row %d Trim Out col %d = %q, want '▌'", y-layout.Track.Y, outCol, got)
		}
		for x := layout.Track.X; x < layout.Track.X+layout.Track.W; x++ {
			switch grid[y][x] {
			case '[', ']', '┌', '└', '┐', '┘':
				t.Errorf("unexpected legacy trim handle glyph %q at track (%d,%d)", grid[y][x], x, y)
			}
		}
	}

	if !strings.Contains(out, bgTrimOut+fgYellow+"▐") {
		t.Error("expected Trim In handle styled with bgTrimOut+fgYellow")
	}
	if !strings.Contains(out, bgTrimOut+fgYellow+"▌") {
		t.Error("expected Trim Out handle styled with bgTrimOut+fgYellow")
	}
	if strings.Contains(out, bgPillYellow+ansiBold+fgYellow+"▐") || strings.Contains(out, bgPillYellow+ansiBold+fgYellow+"▌") {
		t.Error("did not expect legacy bgPillYellow+ansiBold+fgYellow trim handle styling")
	}

	var foundIn, foundOut bool
	for _, hr := range hits {
		switch hr.Kind {
		case HitTrimIn:
			foundIn = true
			if hr.Priority != hitPriorityTrimHandle {
				t.Errorf("HitTrimIn priority = %d, want %d", hr.Priority, hitPriorityTrimHandle)
			}
			if !hr.Rect.Contains(inCol, layout.Track.Y) || hr.Rect.H != layout.Track.H {
				t.Errorf("HitTrimIn rect %+v does not cover inCol=%d across track %+v", hr.Rect, inCol, layout.Track)
			}
		case HitTrimOut:
			foundOut = true
			if hr.Priority != hitPriorityTrimHandle {
				t.Errorf("HitTrimOut priority = %d, want %d", hr.Priority, hitPriorityTrimHandle)
			}
			if !hr.Rect.Contains(outCol, layout.Track.Y) || hr.Rect.H != layout.Track.H {
				t.Errorf("HitTrimOut rect %+v does not cover outCol=%d across track %+v", hr.Rect, outCol, layout.Track)
			}
		}
	}
	if !foundIn || !foundOut {
		t.Fatalf("expected both HitTrimIn and HitTrimOut regions, got foundIn=%v foundOut=%v", foundIn, foundOut)
	}
}

func TestRenderTransportToggleWidthsStable(t *testing.T) {
	findBtn := func(t *testing.T, hits []HitRegion, id ButtonID) Rect {
		t.Helper()
		for _, hr := range hits {
			if hr.Kind == HitButton && hr.Button == id {
				return hr.Rect
			}
		}
		t.Fatalf("missing HitButton %v", id)
		return Rect{}
	}

	cases := []struct {
		name string
		cols int
		rows int
	}{
		{name: "standard", cols: 120, rows: 36},
		{name: "compact", cols: 80, rows: 24},
	}

	buttons := []ButtonID{BtnSpeed, BtnLoop, BtnShowHidden}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			doc := sampleDoc()
			layout := ComputeLayout(tc.cols, tc.rows, false)
			var base map[ButtonID]Rect

			for _, loop := range []bool{false, true} {
				for _, showHidden := range []bool{false, true} {
					st := sampleState(doc)
					st.Loop = loop
					st.ShowHidden = showHidden

					_, hits := RenderChrome(layout, st)
					cur := make(map[ButtonID]Rect, len(buttons))
					for _, btn := range buttons {
						cur[btn] = findBtn(t, hits, btn)
					}

					if base == nil {
						base = cur
						continue
					}

					for _, btn := range buttons {
						if cur[btn].X != base[btn].X || cur[btn].W != base[btn].W {
							t.Errorf("loop=%v showHidden=%v btn=%v rect=(X:%d W:%d), want (X:%d W:%d)",
								loop, showHidden, btn, cur[btn].X, cur[btn].W, base[btn].X, base[btn].W)
						}
					}
				}
			}
		})
	}
}
