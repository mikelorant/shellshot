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
		FileSize:     142 * 1024,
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
		"Saved",
		"Preview",
		"Details",
		"Source",
		"80×24 · 14.3s · 142 KB",
		"Kept",
		"11.7s (−2.6s)",
		"Counts",
		"3 scenes · 1 hidden",
		"Settings",
		" Speed   ",
		" 0.5×  1×  2×  4× ",
		" Loop    ",
		" ON  ",
		" Hidden  ",
		" OFF ",
		"Spans (4)",
		"setup",
		"table",
		"redact",
		"summary",
		"In 0:00.5",
		"Out 0:13.6",
		"Sel 0:02.0–0:03.5",
		"⏸ Pause",
		"Timeline (zoom 1.0×)",
		"SCENE",
		"HIDDEN",
		" Hide ",
		" Unhide ",
		" Split ",
		"● Ready",
		"? help",
	} {
		if !strings.Contains(plain, want) {
			t.Errorf("standard render missing %q", want)
		}
	}

	// Ensure removed duplication/shortcuts are absent.
	for _, forbid := range []string{
		"KITTY GFX",
		"HALFBLOCK",
		"TEXT PREVIEW",
		"[Tab] focus",
		"Save ^S",
		"drag ruler=scrub",
		"120×36 standard",
		"● UNSAVED",
		"● ACTIVE",
		"SELECTED",
		"h Hide",
		"u Unhide",
		"x Split",
	} {
		if strings.Contains(plain, forbid) {
			t.Errorf("standard render must not contain %q", forbid)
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
		BtnSpeed, BtnLoop, BtnShowHidden, BtnHideSel, BtnUnhide, BtnSplit, BtnAddScene,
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
		"Preview",
		"List (4)",
		"Saved",
		"table",
		"? help",
	} {
		if !strings.Contains(plain, want) {
			t.Errorf("compact render missing %q", want)
		}
	}
	for _, forbid := range []string{"TEXT PREVIEW", "[L] list", "Save ^S"} {
		if strings.Contains(plain, forbid) {
			t.Errorf("compact render must not contain %q", forbid)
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

	// Open drawer exposes span rows inside the overlay panel and blocks
	// underlying viewport, transport, and timeline hits inside SpansPanel.
	drawerLayout := ComputeLayout(80, 24, true)
	st.DrawerOpen = true
	st.Playhead = doc.Duration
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
	hm := HitMap{Regions: drawerHits}
	for y := drawerLayout.SpansPanel.Y; y < drawerLayout.SpansPanel.Y+drawerLayout.SpansPanel.H; y++ {
		for x := drawerLayout.SpansPanel.X; x < drawerLayout.SpansPanel.X+drawerLayout.SpansPanel.W; x++ {
			hr, ok := hm.HitTest(x, y)
			if !ok {
				continue
			}
			switch hr.Kind {
			case HitViewport, HitTrack, HitRuler, HitPlayhead, HitTrimIn, HitTrimOut, HitSpanScene, HitSpanHidden:
				t.Errorf("drawer cell (%d,%d) leaked through to %s", x, y, hr.Kind)
			case HitButton:
				if hr.Button != BtnHideSel && hr.Button != BtnUnhide && hr.Button != BtnSplit && hr.Button != BtnAddScene {
					t.Errorf("drawer cell (%d,%d) leaked through to button %s", x, y, hr.Button)
				}
			}
		}
	}
	// Uncovered left portions of Viewport, Track, and Ruler remain interactive.
	if hr, ok := hm.HitTest(drawerLayout.PreviewInner.X, drawerLayout.PreviewInner.Y); !ok || hr.Kind != HitViewport {
		t.Errorf("expected uncovered PreviewInner to remain HitViewport, got %+v ok=%v", hr, ok)
	}
	if hr, ok := hm.HitTest(drawerLayout.Ruler.X, drawerLayout.Ruler.Y); !ok || hr.Kind != HitRuler {
		t.Errorf("expected uncovered Ruler to remain HitRuler, got %+v ok=%v", hr, ok)
	}
	if hr, ok := hm.HitTest(drawerLayout.Track.X, drawerLayout.Track.Y); !ok || hr.Kind != HitTrack {
		t.Errorf("expected uncovered Track to remain HitTrack, got %+v ok=%v", hr, ok)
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

func TestRenderChromeDirtySavePill(t *testing.T) {
	doc := sampleDoc()
	layout := ComputeLayout(120, 36, false)

	cleanOut, _ := RenderChrome(layout, sampleState(doc))
	cleanGrid := renderVirtualGrid(cleanOut, layout.Cols, layout.Rows, ' ')
	cleanHeader := string(cleanGrid[layout.Header.Y])
	if strings.Contains(cleanHeader, "demo.shot ●") {
		t.Fatalf("clean doc must not display dirty dot next to filename, got %q", cleanHeader)
	}
	if !strings.Contains(cleanHeader, " Saved ") {
		t.Fatalf("clean doc must display Saved pill, got %q", cleanHeader)
	}
	if strings.Contains(cleanHeader, "● Save") || strings.Contains(cleanHeader, "UNSAVED") {
		t.Fatalf("clean doc must not display unsaved save pill, got %q", cleanHeader)
	}

	doc.Rev++
	dirtyOut, _ := RenderChrome(layout, sampleState(doc))
	dirtyGrid := renderVirtualGrid(dirtyOut, layout.Cols, layout.Rows, ' ')
	dirtyHeader := string(dirtyGrid[layout.Header.Y])
	if strings.Contains(dirtyHeader, "demo.shot ●") {
		t.Fatalf("dirty doc must not display extra dirty dot next to filename, got %q", dirtyHeader)
	}
	if !strings.Contains(dirtyHeader, " ● Save ") {
		t.Fatalf("dirty doc must display '● Save' pill, got %q", dirtyHeader)
	}
	if strings.Contains(string(dirtyGrid[layout.Status.Y]), "Modified") {
		t.Fatalf("status bar must not repeat Modified, got %q", string(dirtyGrid[layout.Status.Y]))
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
		mode   string
		forbid string
	}{
		{"Kitty", "KITTY GFX"},
		{"halfblock", "HALFBLOCK"},
		{"TEXT", "TEXT PREVIEW"},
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
		if strings.Contains(plain, tc.forbid) {
			t.Errorf("mode %q must not display protocol pill %q", tc.mode, tc.forbid)
		}

		grid := renderVirtualGrid(out, layout.Cols, layout.Rows, ' ')
		for _, box := range []struct {
			name string
			r    Rect
		}{
			{"PreviewOuter", layout.PreviewOuter},
			{"DetailsPanel", layout.DetailsPanel},
			{"SettingsPanel", layout.SettingsPanel},
			{"SpansPanel", layout.SpansPanel},
			{"Timeline", layout.Timeline},
		} {
			assertRoundedBox(t, grid, box.name, box.r)
		}

		// Help modal must also use rounded corners when open.
		st.HelpOpen = true
		helpOut, _ := RenderChrome(layout, st)
		helpGrid := renderVirtualGrid(helpOut, layout.Cols, layout.Rows, ' ')
		tlX, tlY, brX, brY := -1, -1, -1, -1
		for y := 0; y < layout.Rows; y++ {
			for x := 0; x < layout.Cols; x++ {
				if helpGrid[y][x] == '╭' && y > 0 && x > 0 {
					if y+1 < layout.Rows && x+1 < layout.Cols && strings.Contains(string(helpGrid[y][x:min(layout.Cols, x+24)]), "Keyboard Shortcuts") {
						tlX, tlY = x, y
					}
				}
			}
		}
		if tlX >= 0 && tlY >= 0 {
			for x := tlX + 1; x < layout.Cols; x++ {
				if helpGrid[tlY][x] == '╮' {
					brX = x
					break
				}
			}
			for y := tlY + 1; y < layout.Rows; y++ {
				if helpGrid[y][tlX] == '╰' {
					brY = y
					break
				}
			}
		}
		if tlX < 0 || tlY < 0 || brX <= tlX || brY <= tlY {
			t.Fatalf("HelpModal rounded box not found: tl=(%d,%d) br=(%d,%d)", tlX, tlY, brX, brY)
		}
		helpRect := Rect{X: tlX, Y: tlY, W: brX - tlX + 1, H: brY - tlY + 1}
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

func TestRenderChromeActivityGradient(t *testing.T) {
	// Stop endpoints and clamping.
	if got := activityBarColor(-1, false, false); got != "\x1b[38;2;59;89;152m" {
		t.Errorf("normal(-1) = %q, want #3b5998", got)
	}
	if got := activityBarColor(math.NaN(), false, false); got != "\x1b[38;2;59;89;152m" {
		t.Errorf("normal(NaN) = %q, want #3b5998", got)
	}
	if got := activityBarColor(2, false, false); got != "\x1b[38;2;180;240;255m" {
		t.Errorf("normal(2) = %q, want #b4f0ff", got)
	}
	if got := activityBarColor(0, true, false); got != "\x1b[38;2;76;159;214m" {
		t.Errorf("selected(0) = %q, want #4c9fd6", got)
	}
	if got := activityBarColor(1, true, false); got != "\x1b[38;2;208;247;255m" {
		t.Errorf("selected(1) = %q, want #d0f7ff", got)
	}
	if got := activityBarColor(0, false, true); got != "\x1b[38;2;49;55;74m" {
		t.Errorf("trimmed(0) = %q, want #31374a", got)
	}
	if got := activityBarColor(1, false, true); got != "\x1b[38;2;88;99;130m" {
		t.Errorf("trimmed(1) = %q, want #586382", got)
	}

	// Render a multi-row track with trimmed, selected, and normal full-height spikes.
	doc := sampleDoc()
	doc.Duration = 10 * time.Second
	doc.Spans = nil
	doc.Trim = Trim{In: 2 * time.Second, Out: 10 * time.Second}

	layout := ComputeLayout(120, 36, false)
	track := layout.Track
	if track.H < 4 {
		t.Fatalf("expected track.H >= 4 for multi-row gradient test, got %d", track.H)
	}
	graphStartRow := 1
	graphH := track.H - graphStartRow
	maxUnits := graphH * 8

	trimCol := TimeToCol(500*time.Millisecond, track, 0, doc.Duration)
	selCol := TimeToCol(4*time.Second, track, 0, doc.Duration)
	normCol := TimeToCol(7*time.Second, track, 0, doc.Duration)

	act := make([]float64, track.W)
	act[trimCol-track.X] = 1
	act[selCol-track.X] = 1
	act[normCol-track.X] = 1

	st := sampleState(doc)
	st.ViewStart = 0
	st.ViewEnd = doc.Duration
	st.Playhead = 9500 * time.Millisecond
	st.Selection = Selection{HasSel: true, SelStart: 3500 * time.Millisecond, SelEnd: 4500 * time.Millisecond}
	st.Activity = act

	out, _ := RenderChrome(layout, st)
	fgGrid := renderVirtualFgGrid(out, layout.Cols, layout.Rows)

	seenNormal := make(map[string]bool)
	for row := graphStartRow; row < track.H; row++ {
		y := track.Y + row
		rowFromBottom := track.H - 1 - row
		frac := float64(rowFromBottom*8+8) / float64(maxUnits)

		gotNorm := fgGrid[y][normCol]
		wantNorm := activityBarColor(frac, false, false)
		if gotNorm != wantNorm {
			t.Errorf("row %d normal fg = %q, want %q", row, gotNorm, wantNorm)
		}
		seenNormal[gotNorm] = true

		gotSel := fgGrid[y][selCol]
		wantSel := activityBarColor(frac, true, false)
		if gotSel != wantSel {
			t.Errorf("row %d selected fg = %q, want %q", row, gotSel, wantSel)
		}

		gotTrim := fgGrid[y][trimCol]
		wantTrim := activityBarColor(frac, false, true)
		if gotTrim != wantTrim {
			t.Errorf("row %d trimmed fg = %q, want %q", row, gotTrim, wantTrim)
		}

		if gotNorm == gotSel || gotNorm == gotTrim || gotSel == gotTrim {
			t.Errorf("row %d expected distinct normal/selected/trimmed colors, got %q / %q / %q", row, gotNorm, gotSel, gotTrim)
		}
	}
	if len(seenNormal) != graphH {
		t.Errorf("expected %d distinct normal gradient colors across rows, got %d: %v", graphH, len(seenNormal), seenNormal)
	}

	// Single-row track uses bar intensity (units/8) for its gradient.
	oneRow := layout
	oneRow.Track = Rect{X: track.X, Y: track.Y, W: track.W, H: 1}
	lowCol := TimeToCol(6*time.Second, oneRow.Track, 0, doc.Duration)
	highCol := TimeToCol(8*time.Second, oneRow.Track, 0, doc.Duration)
	oneAct := make([]float64, oneRow.Track.W)
	oneAct[lowCol-oneRow.Track.X] = 0.25 // units = 2
	oneAct[highCol-oneRow.Track.X] = 1.0 // units = 8
	st.Activity = oneAct
	st.Selection = Selection{}
	oneOut, _ := RenderChrome(oneRow, st)
	oneFg := renderVirtualFgGrid(oneOut, oneRow.Cols, oneRow.Rows)
	lowFg := oneFg[oneRow.Track.Y][lowCol]
	highFg := oneFg[oneRow.Track.Y][highCol]
	if lowFg != activityBarColor(2.0/8.0, false, false) {
		t.Errorf("1-row low bar fg = %q, want %q", lowFg, activityBarColor(2.0/8.0, false, false))
	}
	if highFg != activityBarColor(1.0, false, false) {
		t.Errorf("1-row high bar fg = %q, want %q", highFg, activityBarColor(1.0, false, false))
	}
	if lowFg == highFg {
		t.Errorf("1-row graph expected distinct colors for low vs high bars, both %q", lowFg)
	}
}

func renderVirtualFgGrid(out string, cols, rows int) [][]string {
	grid := make([][]string, rows)
	for y := range grid {
		grid[y] = make([]string, cols)
	}
	r, c := 0, 0
	curFg := ""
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
				switch cmd {
				case 'H':
					parts := strings.Split(params, ";")
					if len(parts) == 2 {
						rr, err1 := strconv.Atoi(parts[0])
						cc, err2 := strconv.Atoi(parts[1])
						if err1 == nil && err2 == nil {
							r, c = rr-1, cc-1
						}
					}
				case 'm':
					if params == "0" || params == "" {
						curFg = ""
					} else if strings.HasPrefix(params, "38;2;") {
						curFg = "\x1b[" + params + "m"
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
			grid[r][c] = curFg
		}
		c += w
		i += size
	}
	return grid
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
			checkNoStale("SpanStrip", layout.SpanStrip, false)
			checkNoStale("Footer", layout.Footer, false)
			checkNoStale("Status", layout.Status, false)

			for _, panel := range []struct {
				name string
				r    Rect
			}{
				{"DetailsPanel", layout.DetailsPanel},
				{"SettingsPanel", layout.SettingsPanel},
			} {
				if !panel.r.Empty() && panel.r.W > 2 && panel.r.H > 2 {
					inner := Rect{X: panel.r.X + 1, Y: panel.r.Y + 1, W: panel.r.W - 2, H: panel.r.H - 2}
					checkNoStale(panel.name+" interior", inner, false)
				}
			}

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
		"● Save",
		" Hidden   ON  ",
		" Loop     OFF ",
		" 2× ",
	} {
		if !strings.Contains(plain, want) {
			t.Errorf("missing %q in dirty/show-hidden render", want)
		}
	}
	if !strings.Contains(out, "\x1b[48;2;166;227;161m") {
		t.Error("expected green highlight background on ● Save pill when dirty")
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
	recorded := time.Date(2026, 12, 25, 9, 21, 0, 0, time.Local)
	st.RecordedAt = recorded
	st.InfoOpen = true
	outOpen, _ := RenderChrome(layout, st)
	assertSyncWrapped(t, outOpen)
	plain := ansi.Strip(outOpen)
	for _, want := range []string{
		"Recording Info",
		"80×24 · 14.3s · 142 KB",
		"2026-12-25 09:21",
		formatShortDuration(doc.KeptDuration()),
		formatClock(doc.Trim.In),
		formatClock(doc.Trim.EffectiveOut(doc.Duration)),
		"3 scenes · 1 hidden · 2 marks",
		"Esc or click to close",
	} {
		if !strings.Contains(plain, want) {
			t.Errorf("InfoOpen modal missing %q", want)
		}
	}
	// Verify zero RecordedAt displays em dash in the info modal.
	stZero := st
	stZero.RecordedAt = time.Time{}
	outZero, _ := RenderChrome(layout, stZero)
	gridZero := renderVirtualGrid(outZero, layout.Cols, layout.Rows, ' ')
	var zeroInfo strings.Builder
	for y := layout.PreviewInner.Y; y < layout.PreviewInner.Y+layout.PreviewInner.H; y++ {
		zeroInfo.WriteString(string(gridZero[y][layout.PreviewInner.X : layout.PreviewInner.X+layout.PreviewInner.W]))
		zeroInfo.WriteByte('\n')
	}
	if !strings.Contains(zeroInfo.String(), "Date    —") {
		t.Errorf("InfoOpen modal missing 'Date    —' for zero RecordedAt, got %q", zeroInfo.String())
	}
	// Verify removed Graphics and duplicate File labels are omitted from the info modal.
	var infoLines strings.Builder
	gridOpen := renderVirtualGrid(outOpen, layout.Cols, layout.Rows, ' ')
	for y := layout.PreviewInner.Y; y < layout.PreviewInner.Y+layout.PreviewInner.H; y++ {
		infoLines.WriteString(string(gridOpen[y][layout.PreviewInner.X : layout.PreviewInner.X+layout.PreviewInner.W]))
		infoLines.WriteByte('\n')
	}
	infoText := infoLines.String()
	for _, forbid := range []string{"Graphics", "File", "Kitty", "demo.shot"} {
		if strings.Contains(infoText, forbid) {
			t.Errorf("InfoOpen modal must not contain %q (got %q)", forbid, infoText)
		}
	}
	// Verify modal rounded box sits inside PreviewInner.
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
	btnLabel := " List (1) "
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
	renderHeader(&b, layout, st, &hits)
	assertNoBoldAt(t, b.String(), " Saved ")
}

func TestRenderSpansPanelCompactCardDurResetAndSplitButton(t *testing.T) {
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
	if !strings.Contains(out, bgCardActive+fgBlue+"▌") {
		t.Fatalf("expected selected 1-row scene card to use bgCardActive and ▌ bar")
	}

	plain := ansi.Strip(out)
	if !strings.Contains(plain, "▸ 01 S setup") {
		t.Fatalf("expected selected 1-row card to use '▸ ' prefix, got %q", plain)
	}
	if strings.Contains(plain, "● 01 S setup") {
		t.Fatalf("selected 1-row card must not use '● ' prefix, got %q", plain)
	}
	for _, want := range []string{" Hide ", " Unhide ", " Split "} {
		if !strings.Contains(plain, want) {
			t.Fatalf("expected clickable %q pill in footer, got %q", want, plain)
		}
	}
	if strings.Contains(plain, "x Split") || strings.Contains(plain, "[Tab] focus") {
		t.Fatalf("expected shortcut hints dropped from SpansPanel, got %q", plain)
	}
	foundSplit := false
	for _, hr := range hits.Regions {
		if hr.Kind == HitButton && hr.Button == BtnSplit {
			foundSplit = true
			break
		}
	}
	if !foundSplit {
		t.Fatal("expected BtnSplit HitRegion in SpansPanel footer")
	}
}

func TestRenderSpansPanelCompactCardPlayheadArrow(t *testing.T) {
	doc := sampleDoc()
	st := sampleState(doc)
	st.SelectedSpan = 0
	st.Playhead = time.Second // inside span 0 ([0, 4.2s))
	st.FocusSpans = true
	_, _, _, _, spans := docSnapshot(doc)
	// Height 8 with 4 spans forces 1-row cards while leaving footer visible.
	layout := Layout{SpansPanel: Rect{X: 0, Y: 0, W: 38, H: 8}, Cols: 38, Rows: 8}

	var b strings.Builder
	var hits HitMap
	renderSpansPanel(&b, layout, st, spans, &hits)
	out := b.String()

	assertNoBoldAt(t, out, "4.2s ")
	wantArrowSeq := bgCardActive + ansiBold + fgWhite + "▼ "
	if !strings.Contains(out, wantArrowSeq) {
		t.Fatalf("expected compact 1-row in-playhead card to render bold white '▼ ' on bgCardActive, got %q", out)
	}
	grid := renderVirtualGrid(out, layout.Cols, layout.Rows, ' ')
	foundArrow := false
	for y := 0; y < layout.Rows; y++ {
		line := string(grid[y])
		if strings.Contains(line, "setup") {
			if !strings.Contains(line, "▼ ") {
				t.Fatalf("expected compact row for setup to contain '▼ ', got %q", line)
			}
			foundArrow = true
			break
		}
	}
	if !foundArrow {
		t.Fatal("compact row for setup not found in rendered grid")
	}
}

func TestRenderChromeDetailsPanel(t *testing.T) {
	layout := ComputeLayout(120, 36, false)

	t.Run("full details with file size and cut", func(t *testing.T) {
		// At 140x36, Spans/Details width is 40 cols (38 inner), fitting all 29 chars of Counts untruncated.
		wide := ComputeLayout(140, 36, false)
		doc := sampleDoc()
		st := sampleState(doc)
		st.Marks = []Mark{{At: time.Second, Label: "m1"}, {At: 2 * time.Second, Label: "m2"}}
		out, _ := RenderChrome(wide, st)
		plain := ansi.Strip(out)
		for _, want := range []string{"80×24 · 14.3s · 142 KB", "11.7s (−2.6s)", "3 scenes · 1 hidden · 2 marks"} {
			if !strings.Contains(plain, want) {
				t.Errorf("DetailsPanel missing %q", want)
			}
		}
	})

	t.Run("omits unknown source parts and zero counts", func(t *testing.T) {
		doc := NewDoc(10*time.Second, nil, Trim{}, nil)
		doc.MarkSaved()
		st := ViewState{FileName: "bare.shot", Doc: doc}
		out, _ := RenderChrome(layout, st)
		grid := renderVirtualGrid(out, layout.Cols, layout.Rows, ' ')
		var panel strings.Builder
		for y := layout.DetailsPanel.Y + 1; y < layout.DetailsPanel.Y+layout.DetailsPanel.H-1; y++ {
			panel.WriteString(string(grid[y][layout.DetailsPanel.X+1 : layout.DetailsPanel.X+layout.DetailsPanel.W-1]))
			panel.WriteByte('\n')
		}
		text := panel.String()
		if !strings.Contains(text, "10.0s") {
			t.Errorf("expected duration in Source, got %q", text)
		}
		if strings.Contains(text, "−") {
			t.Errorf("expected no cut suffix when kept == dur, got %q", text)
		}
		if !strings.Contains(text, "0 spans") {
			t.Errorf("expected '0 spans' when all counts are zero, got %q", text)
		}
		if strings.Contains(text, "hidden") || strings.Contains(text, "mark") {
			t.Errorf("expected zero hidden/marks omitted, got %q", text)
		}
		if !strings.Contains(text, "Date    —") {
			t.Errorf("expected em dash for zero RecordedAt, got %q", text)
		}
	})

	t.Run("recorded date fits cleanly at 100x30", func(t *testing.T) {
		minLayout := ComputeLayout(MinStandardCols, MinStandardRows, false)
		doc := sampleDoc()
		st := sampleState(doc)
		st.RecordedAt = time.Date(2026, 12, 25, 9, 21, 0, 0, time.UTC)
		wantDate := st.RecordedAt.Local().Format("2006-01-02 15:04")
		out, _ := RenderChrome(minLayout, st)
		grid := renderVirtualGrid(out, minLayout.Cols, minLayout.Rows, ' ')
		var panel strings.Builder
		for y := minLayout.DetailsPanel.Y + 1; y < minLayout.DetailsPanel.Y+minLayout.DetailsPanel.H-1; y++ {
			panel.WriteString(string(grid[y][minLayout.DetailsPanel.X+1 : minLayout.DetailsPanel.X+minLayout.DetailsPanel.W-1]))
			panel.WriteByte('\n')
		}
		text := panel.String()
		wantRow := " Date    " + wantDate
		if !strings.Contains(text, wantRow) {
			t.Errorf("DetailsPanel at 100x30 missing %q, got:\n%s", wantRow, text)
		}
		for _, line := range strings.Split(text, "\n") {
			if strings.Contains(line, "Date") && strings.Contains(line, "…") {
				t.Errorf("Date row truncated at 100x30: %q", line)
			}
		}
		if minLayout.SpansPanel.H < 3 {
			t.Errorf("SpansPanel.H = %d at 100x30, want >= 3", minLayout.SpansPanel.H)
		}
	})
}

func TestRenderChromeSettingsPanelFixedWidth(t *testing.T) {
	doc := sampleDoc()
	layout := ComputeLayout(120, 36, false)

	innerX := layout.SettingsPanel.X + 1
	innerY := layout.SettingsPanel.Y + 1
	valX := innerX + 9
	detailsValX := layout.DetailsPanel.X + 1 + 9
	if valX != detailsValX {
		t.Fatalf("Settings value X (%d) != Details value X (%d)", valX, detailsValX)
	}
	if layout.SettingsPanel.H != 5 {
		t.Fatalf("SettingsPanel.H = %d, want 5", layout.SettingsPanel.H)
	}

	var speedRect, loopRect, hiddenRect Rect
	for _, loop := range []bool{false, true} {
		for _, showHidden := range []bool{false, true} {
			st := sampleState(doc)
			st.Loop = loop
			st.ShowHidden = showHidden
			out, hits := RenderChrome(layout, st)
			grid := renderVirtualGrid(out, layout.Cols, layout.Rows, ' ')

			speedSegs := " 0.5×  1×  2×  4× "
			row1 := string(grid[innerY][innerX : innerX+9+len([]rune(speedSegs))])
			if want := " Speed   " + speedSegs; row1 != want {
				t.Errorf("loop=%v showHidden=%v row1 = %q, want %q", loop, showHidden, row1, want)
			}

			wantLoopVal := " OFF "
			if loop {
				wantLoopVal = " ON  "
			}
			row2 := string(grid[innerY+1][innerX : innerX+9+5])
			if want := " Loop    " + wantLoopVal; row2 != want {
				t.Errorf("loop=%v showHidden=%v row2 = %q, want %q", loop, showHidden, row2, want)
			}

			wantHiddenVal := " OFF "
			if showHidden {
				wantHiddenVal = " ON  "
			}
			row3 := string(grid[innerY+2][innerX : innerX+9+5])
			if want := " Hidden  " + wantHiddenVal; row3 != want {
				t.Errorf("loop=%v showHidden=%v row3 = %q, want %q", loop, showHidden, row3, want)
			}

			var curSpeed, curLoop, curHidden Rect
			for _, hr := range hits {
				if hr.Kind != HitButton {
					continue
				}
				switch hr.Button {
				case BtnSpeed:
					curSpeed = hr.Rect
				case BtnLoop:
					curLoop = hr.Rect
				case BtnShowHidden:
					curHidden = hr.Rect
				}
			}
			if curSpeed.Empty() || curLoop.Empty() || curHidden.Empty() {
				t.Fatalf("missing Speed/Loop/Hidden hit regions for loop=%v showHidden=%v", loop, showHidden)
			}

			wantSpeed := Rect{X: valX, Y: innerY, W: 18, H: 1}
			wantLoop := Rect{X: valX, Y: innerY + 1, W: 5, H: 1}
			wantHidden := Rect{X: valX, Y: innerY + 2, W: 5, H: 1}
			if curSpeed != wantSpeed {
				t.Errorf("BtnSpeed rect = %+v, want %+v", curSpeed, wantSpeed)
			}
			if curLoop != wantLoop {
				t.Errorf("BtnLoop rect = %+v, want %+v", curLoop, wantLoop)
			}
			if curHidden != wantHidden {
				t.Errorf("BtnShowHidden rect = %+v, want %+v", curHidden, wantHidden)
			}

			if loopRect.Empty() {
				speedRect, loopRect, hiddenRect = curSpeed, curLoop, curHidden
			} else {
				if curSpeed != speedRect {
					t.Errorf("BtnSpeed shifted for loop=%v showHidden=%v: got %+v, want %+v", loop, showHidden, curSpeed, speedRect)
				}
				if curLoop != loopRect {
					t.Errorf("BtnLoop shifted for loop=%v showHidden=%v: got %+v, want %+v", loop, showHidden, curLoop, loopRect)
				}
				if curHidden != hiddenRect {
					t.Errorf("BtnShowHidden shifted for loop=%v showHidden=%v: got %+v, want %+v", loop, showHidden, curHidden, hiddenRect)
				}
			}
		}
	}

	// Verify active/inactive/hover ANSI styles on Settings controls.
	st := sampleState(doc)
	st.Speed = 1
	st.Loop = true
	st.ShowHidden = true
	out, _ := RenderChrome(layout, st)
	if !strings.Contains(out, bgPillBlue+ansiBold+fgBlue+" 1× "+ansiReset) {
		t.Error("expected active blue style on selected ' 1× ' speed segment")
	}
	if !strings.Contains(out, bgPill+fgMuted+" 2× "+ansiReset) {
		t.Error("expected inactive pill style on unselected ' 2× ' speed segment")
	}
	if !strings.Contains(out, bgPillGreen+ansiBold+fgGreen+" ON  "+ansiReset) {
		t.Error("expected green ON style on Loop toggle pill")
	}
	if !strings.Contains(out, bgHiddenStrong+ansiBold+fgRed+" ON  "+ansiReset) {
		t.Error("expected red ON style on Hidden toggle pill")
	}

	st.HoverButton = BtnSpeed
	outHoverSpeed, _ := RenderChrome(layout, st)
	if !strings.Contains(outHoverSpeed, bgPillHover+ansiBold+fgWhite+" 1× "+ansiReset) {
		t.Error("expected hover style on active hovered ' 1× ' speed segment")
	}
	st.HoverButton = BtnLoop
	outHoverLoop, _ := RenderChrome(layout, st)
	if !strings.Contains(outHoverLoop, bgPillHover+ansiBold+fgWhite+" ON  "+ansiReset) {
		t.Error("expected hover style on hovered Loop pill")
	}

	// At MinStandardCols (100×30, innerW=28), segmented speed control fits with >=1-col right margin.
	minLayout := ComputeLayout(MinStandardCols, MinStandardRows, false)
	if minLayout.SettingsPanel.W-2 < 9+18+1 {
		t.Fatalf("MinStandard SettingsPanel innerW=%d too narrow for 9+18+1", minLayout.SettingsPanel.W-2)
	}
	minOut, minHits := RenderChrome(minLayout, sampleState(doc))
	assertHitsInBounds(t, minHits, minLayout.Cols, minLayout.Rows)
	minGrid := renderVirtualGrid(minOut, minLayout.Cols, minLayout.Rows, ' ')
	minInnerX := minLayout.SettingsPanel.X + 1
	minInnerY := minLayout.SettingsPanel.Y + 1
	minSpeed := " 0.5×  1×  2×  4× "
	if got := string(minGrid[minInnerY][minInnerX : minInnerX+9+len([]rune(minSpeed))]); got != " Speed   "+minSpeed {
		t.Errorf("MinStandard speed row = %q, want %q", got, " Speed   "+minSpeed)
	}
}

func TestRenderChromeTransportStandardAnchors(t *testing.T) {
	doc := sampleDoc()
	layout := ComputeLayout(120, 36, false)

	st := sampleState(doc)
	out, _ := RenderChrome(layout, st)
	grid := renderVirtualGrid(out, layout.Cols, layout.Rows, ' ')
	row := string(grid[layout.Transport.Y])
	if !strings.HasPrefix(row, " In 0:00.5") {
		t.Errorf("expected In anchored left on transport row, got %q", row)
	}
	if !strings.HasSuffix(row, "Out 0:13.6 ") {
		t.Errorf("expected Out anchored right on transport row, got %q", row)
	}
	if !strings.Contains(row, "Sel 0:02.0–0:03.5") {
		t.Errorf("expected active Sel on transport row, got %q", row)
	}

	st.Selection = Selection{}
	outNoSel, _ := RenderChrome(layout, st)
	gridNoSel := renderVirtualGrid(outNoSel, layout.Cols, layout.Rows, ' ')
	rowNoSel := string(gridNoSel[layout.Transport.Y])
	if strings.Contains(rowNoSel, "Sel ") {
		t.Errorf("expected no Sel when selection is inactive, got %q", rowNoSel)
	}
}

func captureTransportRow(t *testing.T, layout Layout, st ViewState, tc string) (map[ButtonID]Rect, int, string) {
	t.Helper()
	transportBtns := []ButtonID{BtnPrev, BtnStepBack, BtnPlay, BtnStepFwd, BtnNext}
	out, hits := RenderChrome(layout, st)
	btns := make(map[ButtonID]Rect, len(transportBtns))
	for _, hr := range hits {
		if hr.Kind == HitButton {
			btns[hr.Button] = hr.Rect
		}
	}
	grid := renderVirtualGrid(out, layout.Cols, layout.Rows, ' ')
	row := string(grid[layout.Transport.Y])
	tcIdx := displayCol(row, tc)
	if tcIdx < 0 {
		t.Fatalf("timecode %q not found on transport row %q", tc, row)
	}
	return btns, tcIdx, row
}

func assertTransportAligned(t *testing.T, label string, wantBtns, gotBtns map[ButtonID]Rect, wantTC, gotTC int) {
	t.Helper()
	for _, id := range []ButtonID{BtnPrev, BtnStepBack, BtnPlay, BtnStepFwd, BtnNext} {
		wr, ok1 := wantBtns[id]
		gr, ok2 := gotBtns[id]
		if !ok1 || !ok2 {
			t.Fatalf("%s: missing button %v (want=%v got=%v)", label, id, ok1, ok2)
		}
		if wr.X != gr.X || wr.W != gr.W {
			t.Errorf("%s: button %v shifted: before=%+v after=%+v", label, id, wr, gr)
		}
	}
	if wantTC != gotTC {
		t.Errorf("%s: timecode column shifted: before=%d after=%d", label, wantTC, gotTC)
	}
}

func TestRenderChromeTransportStablePlayToggle(t *testing.T) {
	doc := sampleDoc()
	tc := formatTimecode(6500*time.Millisecond) + " / " + formatTimecode(doc.Duration)

	for _, mode := range []struct {
		name   string
		layout Layout
	}{
		{"standard 120x36", ComputeLayout(120, 36, false)},
		{"compact 80x24", ComputeLayout(80, 24, false)},
	} {
		t.Run(mode.name, func(t *testing.T) {
			st := sampleState(doc)
			st.Playing = false
			pausedBtns, pausedTC, _ := captureTransportRow(t, mode.layout, st, tc)
			st.Playing = true
			playingBtns, playingTC, _ := captureTransportRow(t, mode.layout, st, tc)
			assertTransportAligned(t, "Play/Pause toggle", pausedBtns, playingBtns, pausedTC, playingTC)
		})
	}
}

func TestRenderChromeTransportStableSelectionToggle(t *testing.T) {
	doc := sampleDoc()
	layout := ComputeLayout(120, 36, false)
	tc := formatTimecode(6500*time.Millisecond) + " / " + formatTimecode(doc.Duration)
	selText := " Sel 0:02.0–0:03.5 "
	outText := "Out 0:13.6"

	st := sampleState(doc)
	st.Selection = Selection{}
	noSelBtns, noSelTC, _ := captureTransportRow(t, layout, st, tc)

	st = sampleState(doc)
	selBtns, selTC, selRow := captureTransportRow(t, layout, st, tc)
	assertTransportAligned(t, "Sel toggle", noSelBtns, selBtns, noSelTC, selTC)

	selIdx := displayCol(selRow, selText)
	if selIdx < 0 {
		t.Fatalf("selection pill %q not found on transport row %q", selText, selRow)
	}
	outIdx := displayCol(selRow, outText)
	if outIdx < 0 {
		t.Fatalf("Out label %q not found on transport row %q", outText, selRow)
	}
	tcEnd := selTC + ansi.StringWidth(tc)
	selEnd := selIdx + ansi.StringWidth(selText)
	if selIdx < tcEnd+2 || selEnd > outIdx-2 {
		t.Errorf("Sel pill [%d,%d) not strictly between timecode end+2 (%d) and Out-2 (%d): %q",
			selIdx, selEnd, tcEnd+2, outIdx-2, selRow)
	}
}

func displayCol(s, sub string) int {
	byteIdx := strings.Index(s, sub)
	if byteIdx < 0 {
		return -1
	}
	return ansi.StringWidth(s[:byteIdx])
}

func TestFormatFileSize(t *testing.T) {
	for _, tc := range []struct {
		in   int64
		want string
	}{
		{0, ""},
		{-10, ""},
		{512, "512 B"},
		{1536, "1.5 KB"},
		{10*1024 - 1, "10 KB"},
		{142 * 1024, "142 KB"},
		{1023*1024 + 511, "1023 KB"},
		{1023*1024 + 900, "1.0 MB"},
		{1024*1024 - 1, "1.0 MB"},
		{24 * 1024 * 1024 / 10, "2.4 MB"},
		{1024*1024*1024 - 1, "1.0 GB"},
		{3 * 1024 * 1024 * 1024, "3.0 GB"},
	} {
		if got := formatFileSize(tc.in); got != tc.want {
			t.Errorf("formatFileSize(%d) = %q, want %q", tc.in, got, tc.want)
		}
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

func TestRenderAddSceneButtonPromptAndHelp(t *testing.T) {
	doc := sampleDoc()

	// At MinStandardCols (100×30, SpansPanel innerW=28), all 4 footer pills including
	// BtnAddScene must fit completely inside SpansPanel.
	layout := ComputeLayout(MinStandardCols, MinStandardRows, false)
	st := sampleState(doc)
	st.Selection = Selection{HasSel: true, SelStart: 2 * time.Second, SelEnd: 5 * time.Second}
	_, hits := RenderChrome(layout, st)

	foundAdd := false
	innerRight := layout.SpansPanel.X + layout.SpansPanel.W - 1
	for _, hr := range hits {
		if hr.Kind == HitButton && hr.Button == BtnAddScene {
			foundAdd = true
			if hr.Rect.X < layout.SpansPanel.X+1 || hr.Rect.X+hr.Rect.W > innerRight {
				t.Fatalf("BtnAddScene rect %+v exceeds SpansPanel inner bounds [%d, %d)",
					hr.Rect, layout.SpansPanel.X+1, innerRight)
			}
		}
	}
	if !foundAdd {
		t.Fatal("expected BtnAddScene HitRegion in SpansPanel footer at 100×30")
	}

	// Prompt in create mode renders New scene status bar and Create scene footer.
	stdLayout := ComputeLayout(120, 36, false)
	st.RenamePrompt = RenamePrompt{
		Active: true,
		Create: true,
		Start:  2 * time.Second,
		End:    5 * time.Second,
		Input:  "outro",
	}
	frame, _ := RenderChrome(stdLayout, st)
	plain := ansi.Strip(frame)
	for _, want := range []string{"New scene: outro", "Create scene", "Cancel"} {
		if !strings.Contains(plain, want) {
			t.Errorf("create prompt render missing %q", want)
		}
	}

	// Long prompt input tail-windows so cursor and action hints remain visible.
	compactLayout := ComputeLayout(MinCompactCols, MinCompactRows, false)
	longTail := "END_TAIL_123"
	longInput := strings.Repeat("a", 80) + longTail
	for _, tc := range []struct {
		name   string
		create bool
		hint   string
	}{
		{"create", true, "[Enter] Create"},
		{"rename", false, "[Enter] Apply"},
	} {
		st.RenamePrompt = RenamePrompt{Active: true, Create: tc.create, Input: longInput}
		out, _ := RenderChrome(compactLayout, st)
		grid := renderVirtualGrid(out, compactLayout.Cols, compactLayout.Rows, ' ')
		statusRow := string(grid[compactLayout.Status.Y])
		for _, want := range []string{"…", longTail + "█", tc.hint, "[Esc] Cancel"} {
			if !strings.Contains(statusRow, want) {
				t.Errorf("%s long prompt row %q missing %q", tc.name, statusRow, want)
			}
		}
	}

	// Help modal lists add/delete scene keycaps and descriptions.
	st.RenamePrompt = RenamePrompt{}
	st.HelpOpen = true
	helpFrame, _ := RenderChrome(stdLayout, st)
	helpPlain := ansi.Strip(helpFrame)
	for _, want := range []string{" a ", "add scene from sel", " d / Del ", "delete scene"} {
		if !strings.Contains(helpPlain, want) {
			t.Errorf("help modal missing %q", want)
		}
	}
}

func TestRenderChromePlayheadCapHitOnlyTopRow(t *testing.T) {
	doc := sampleDoc()
	doc.Spans = nil
	layout := ComputeLayout(120, 36, false)
	track := layout.Track
	if track.H < 4 {
		t.Fatalf("expected track.H >= 4 for cap row, got %d", track.H)
	}

	st := sampleState(doc)
	st.Playhead = doc.Duration / 2
	out, hits := RenderChrome(layout, st)
	playCol := TimeToCol(st.Playhead, track, 0, doc.Duration)

	wantGrabX := max(track.X, playCol-1)
	wantGrabEnd := min(track.X+track.W-1, playCol+1)
	wantRect := Rect{X: wantGrabX, Y: track.Y, W: wantGrabEnd - wantGrabX + 1, H: 1}

	var playHit HitRegion
	found := false
	for _, hr := range hits {
		if hr.Kind == HitPlayhead {
			playHit = hr
			found = true
			break
		}
	}
	if !found {
		t.Fatal("missing HitPlayhead region")
	}
	if playHit.Rect != wantRect {
		t.Fatalf("HitPlayhead rect = %+v, want %+v", playHit.Rect, wantRect)
	}

	hm := HitMap{Regions: hits}
	for x := wantGrabX; x <= wantGrabEnd; x++ {
		if hr, ok := hm.HitTest(x, track.Y); !ok || hr.Kind != HitPlayhead {
			t.Errorf("top cap row (%d,%d) hit = %+v ok=%v, want HitPlayhead", x, track.Y, hr, ok)
		}
		for y := track.Y + 1; y < track.Y+track.H; y++ {
			if hr, ok := hm.HitTest(x, y); !ok || hr.Kind != HitTrack {
				t.Errorf("lower track row (%d,%d) hit = %+v ok=%v, want HitTrack", x, y, hr, ok)
			}
		}
	}

	grid := renderVirtualGrid(out, layout.Cols, layout.Rows, ' ')
	if got := grid[track.Y][playCol]; got != '▼' {
		t.Errorf("cap glyph at (%d,%d) = %q, want '▼'", playCol, track.Y, got)
	}
	for y := track.Y + 1; y < track.Y+track.H; y++ {
		if got := grid[y][playCol]; got != '┃' {
			t.Errorf("playhead line glyph at (%d,%d) = %q, want '┃'", playCol, y, got)
		}
	}
}

func TestRenderChromeCompactPlayheadCapGlyph(t *testing.T) {
	cases := []struct {
		name      string
		cols      int
		rows      int
		wantTrack int
	}{
		{name: "compact 80x24", cols: 80, rows: 24, wantTrack: 2},
		{name: "min standard 100x30", cols: 100, rows: 30, wantTrack: 3},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			doc := sampleDoc()
			doc.Spans = nil
			layout := ComputeLayout(tc.cols, tc.rows, false)
			track := layout.Track
			if track.H != tc.wantTrack {
				t.Fatalf("expected %s track.H == %d, got %d", tc.name, tc.wantTrack, track.H)
			}

			st := sampleState(doc)
			st.Playhead = doc.Duration / 2
			out, hits := RenderChrome(layout, st)
			playCol := TimeToCol(st.Playhead, track, 0, doc.Duration)

			hm := HitMap{Regions: hits}
			if hr, ok := hm.HitTest(playCol, track.Y); !ok || hr.Kind != HitPlayhead {
				t.Errorf("top row (%d,%d) hit = %+v ok=%v, want HitPlayhead", playCol, track.Y, hr, ok)
			}
			for y := track.Y + 1; y < track.Y+track.H; y++ {
				if hr, ok := hm.HitTest(playCol, y); !ok || hr.Kind != HitTrack {
					t.Errorf("lower track row (%d,%d) hit = %+v ok=%v, want HitTrack", playCol, y, hr, ok)
				}
			}

			grid := renderVirtualGrid(out, layout.Cols, layout.Rows, ' ')
			if got := grid[track.Y][playCol]; got != '▼' {
				t.Errorf("cap glyph at (%d,%d) = %q, want '▼'", playCol, track.Y, got)
			}
			for y := track.Y + 1; y < track.Y+track.H; y++ {
				if got := grid[y][playCol]; got != '┃' {
					t.Errorf("playhead line glyph at (%d,%d) = %q, want '┃'", playCol, y, got)
				}
			}
		})
	}
}

func TestRenderFooterHintsAndStatusReadyPreserved(t *testing.T) {
	doc := sampleDoc()
	st := sampleState(doc)

	cases := []struct {
		name  string
		cols  int
		rows  int
		wants []string
	}{
		{
			name:  "standard 120x36",
			cols:  120,
			rows:  36,
			wants: []string{" Space play", " m mark", " a add", " d del", " q quit", " ? help"},
		},
		{
			name:  "min standard 100x30",
			cols:  100,
			rows:  30,
			wants: []string{" Space play", " m mark", " a add", " d del", " ? help"},
		},
		{
			name:  "compact 80x24",
			cols:  80,
			rows:  24,
			wants: []string{" Spc play", " m mark", " a add", " d del", " L list", " ? help"},
		},
		{
			name:  "min compact 60x18",
			cols:  60,
			rows:  18,
			wants: []string{" Spc play", " [/] trim", " h hide", " L list", " ^S save", " ? help"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			layout := ComputeLayout(tc.cols, tc.rows, false)
			out, hits := RenderChrome(layout, st)
			assertHitsInBounds(t, hits, layout.Cols, layout.Rows)
			grid := renderVirtualGrid(out, layout.Cols, layout.Rows, ' ')

			footerRow := string(grid[layout.Footer.Y])
			for _, want := range tc.wants {
				if !strings.Contains(footerRow, want) {
					t.Errorf("footer row %q missing %q", footerRow, want)
				}
			}

			// Verify ● Ready stays in the bottom status bar and NOT in the header.
			headerRow := string(grid[layout.Header.Y])
			statusRow := string(grid[layout.Status.Y])
			if strings.Contains(headerRow, "Ready") {
				t.Errorf("header row must not contain Ready, got %q", headerRow)
			}
			if !strings.Contains(statusRow, "● Ready") {
				t.Errorf("status row must contain '● Ready', got %q", statusRow)
			}
		})
	}
}

func TestRenderHelpModalGroupedAndResponsive(t *testing.T) {
	cases := []struct {
		name      string
		cols      int
		rows      int
		twoCol    bool
		sections  []string
		keyTokens []string
		wantHint  bool
	}{
		{
			name:   "standard 120x36",
			cols:   120,
			rows:   36,
			twoCol: true,
			sections: []string{
				"Playback", "Selection & Trim", "Spans & Editing",
				"Timeline & View", "Navigation & Files", "Mouse",
			},
			keyTokens: []string{
				" Space ", " , / . ", " ← / → ", " Shift+←/→ ",
				" Home / End ", " Shift+Home/End ", " Shift+↑/↓ ", " p / n ",
				" m ", " Shift+Click ", " [ / ] ", " { / } ",
				" h ", " u ", " x ", " a ", " r ", " d / Del ",
				" + / - ", " 0 ", " < / > (H/J) ", " s ", " o ", " v ",
				" Tab / L ", " ↑ / ↓ (j/k) ", " ^Z ", " ^Y ", " ^S ", " q ", " ? ",
				" Click preview ", " Dbl-click preview ", " Drag ruler / ▼ ",
				" Drag track ", " Drag ▐ / ▌ ",
			},
			wantHint: true,
		},
		{
			name:   "min standard 100x30",
			cols:   100,
			rows:   30,
			twoCol: true,
			sections: []string{
				"Playback", "Selection & Trim", "Spans & Editing",
				"Timeline & View", "Navigation & Files", "Mouse",
			},
			keyTokens: []string{" Space ", " Shift+↑/↓ ", " m ", " a ", " d / Del ", " Drag ▐ / ▌ "},
			wantHint:  true,
		},
		{
			name:   "compact 80x24",
			cols:   80,
			rows:   24,
			twoCol: false,
			sections: []string{
				"Playback", "Selection & Trim", "Spans & Editing",
				"Timeline & View", "Navigation & Files", "Mouse",
			},
			keyTokens: []string{" Space ", " Shift+↑/↓ ", " m ", " a ", " d / Del ", " ^S ", " ? "},
			wantHint:  true,
		},
		{
			name:      "min compact 60x18",
			cols:      60,
			rows:      18,
			twoCol:    false,
			sections:  []string{"Playback", "Select", "Edit", "View", "Nav", "Mouse"},
			keyTokens: []string{" Space ", " Shift+↑/↓ ", " m ", " h ", " a "},
			wantHint:  true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			layout := ComputeLayout(tc.cols, tc.rows, false)
			var b strings.Builder
			renderHelpModal(&b, layout)
			out := b.String()
			plain := ansi.Strip(out)

			// Styled keycaps must use the same bgPill+fgBright style as renderFooter.
			if !strings.Contains(out, bgPill+fgBright+" Space ") {
				t.Errorf("expected styled bgPill+fgBright keycap for Space")
			}

			// Verify rounded box corners are intact and inside terminal bounds.
			grid := renderVirtualGrid(out, tc.cols, tc.rows, ' ')
			tlX, tlY := -1, -1
			brX, brY := -1, -1
			for y := 0; y < tc.rows; y++ {
				for x := 0; x < tc.cols; x++ {
					switch grid[y][x] {
					case '╭':
						tlX, tlY = x, y
					case '╯':
						brX, brY = x, y
					}
				}
			}
			if tlX < 0 || tlY < 0 || brX <= tlX || brY <= tlY {
				t.Fatalf("help modal box corners missing/invalid: tl=(%d,%d) br=(%d,%d)", tlX, tlY, brX, brY)
			}
			if tlX < 0 || brX >= tc.cols || tlY < 0 || brY >= tc.rows {
				t.Fatalf("help modal box overflows %dx%d: tl=(%d,%d) br=(%d,%d)", tc.cols, tc.rows, tlX, tlY, brX, brY)
			}
			assertRoundedBox(t, grid, tc.name, Rect{X: tlX, Y: tlY, W: brX - tlX + 1, H: brY - tlY + 1})

			// Ensure side borders aren't overwritten inside the modal.
			for y := tlY + 1; y < brY; y++ {
				if grid[y][tlX] != '│' {
					t.Errorf("left border overwritten at (%d,%d): %q", tlX, y, grid[y][tlX])
				}
				if grid[y][brX] != '│' {
					t.Errorf("right border overwritten at (%d,%d): %q", brX, y, grid[y][brX])
				}
			}

			// Check two-column separator presence matches expected mode.
			hasDivider := false
			for y := tlY + 1; y < brY; y++ {
				for x := tlX + 1; x < brX; x++ {
					if grid[y][x] == '│' {
						hasDivider = true
					}
				}
			}
			if tc.twoCol && !hasDivider {
				t.Errorf("expected two-column divider '│' at %dx%d", tc.cols, tc.rows)
			}
			if !tc.twoCol && hasDivider {
				t.Errorf("unexpected two-column divider '│' at %dx%d", tc.cols, tc.rows)
			}

			if !strings.Contains(plain, "Keyboard Shortcuts") {
				t.Errorf("help modal missing title")
			}
			if tc.wantHint && !strings.Contains(plain, "Press ? or Esc to close") {
				t.Errorf("help modal missing close hint")
			}
			for _, sec := range tc.sections {
				if !strings.Contains(plain, sec) {
					t.Errorf("help modal missing section %q", sec)
				}
			}
			for _, tok := range tc.keyTokens {
				if !strings.Contains(plain, tok) {
					t.Errorf("help modal missing keycap %q", tok)
				}
			}
			if tc.twoCol {
				assertNoBoldAt(t, out, "play/pause")
				assertNoBoldAt(t, out, "delete scene")
			}
		})
	}
}

func TestRenderSpansPanelEndDotOnTrailingSpan(t *testing.T) {
	dur := 24*time.Second + 400*time.Millisecond
	doc := &Doc{
		Duration: dur,
		Spans: []SpanItem{
			{ID: 1, Type: event.SpanScene, Name: "intro", Start: 0, End: 22 * time.Second},
			{ID: 2, Type: event.SpanHidden, Name: "tail", Start: 22 * time.Second, End: dur},
		},
	}
	st := sampleState(doc)
	st.SelectedSpan = 0
	st.Playhead = dur
	_, _, _, _, spans := docSnapshot(doc)

	// Height 12 forces 2-row cards where inPlayhead renders the white "▼ " arrow.
	layout := Layout{SpansPanel: Rect{X: 0, Y: 0, W: 38, H: 12}, Cols: 38, Rows: 12}
	var b strings.Builder
	var hits HitMap
	renderSpansPanel(&b, layout, st, spans, &hits)
	grid := renderVirtualGrid(b.String(), layout.Cols, layout.Rows, ' ')

	var introRow, tailRow string
	for y := 0; y < layout.Rows; y++ {
		line := string(grid[y])
		if strings.Contains(line, "intro") {
			introRow = line
		}
		if strings.Contains(line, "tail") {
			tailRow = line
		}
	}
	if strings.Contains(introRow, "● ACTIVE") || strings.Contains(introRow, "SELECTED") {
		t.Fatalf("selected intro card must not show ACTIVE or SELECTED badge, got %q", introRow)
	}
	if !strings.Contains(introRow, "▌") {
		t.Fatalf("expected selected intro card to show ▌ bar, got %q", introRow)
	}
	if !strings.Contains(b.String(), bgCardActive+fgBlue+"▌") {
		t.Fatalf("expected selected intro card to use bgCardActive highlight")
	}
	if !strings.Contains(tailRow, "▼ ") {
		t.Fatalf("expected trailing span ending at dur to show playhead arrow when Playhead==dur, got %q", tailRow)
	}
	if strings.Contains(tailRow, "● ACTIVE") || strings.Contains(tailRow, "SELECTED") {
		t.Fatalf("unselected trailing span must not show ACTIVE or SELECTED badge, got %q", tailRow)
	}
	if !strings.Contains(b.String(), ansiBold+fgWhite+"▼ ") {
		t.Fatalf("expected bold white playhead arrow on trailing span ending at dur")
	}
}

func TestRenderSpansPanelSelectedHighlightAndPlayheadDot(t *testing.T) {
	dur := 10 * time.Second
	doc := &Doc{
		Duration: dur,
		Spans: []SpanItem{
			{ID: 1, Type: event.SpanScene, Name: "intro", Start: 0, End: 5 * time.Second},
			{ID: 2, Type: event.SpanHidden, Name: "secret", Start: 5 * time.Second, End: dur},
		},
	}

	findRow := func(grid [][]rune, needle string) string {
		for _, r := range grid {
			if line := string(r); strings.Contains(line, needle) {
				return line
			}
		}
		return ""
	}

	cases := []struct {
		name         string
		selIdx       int
		playhead     time.Duration
		selName      string
		otherName    string
		wantSelSeq   string
		wantDotSeq   string
		wantOtherSeq string
	}{
		{
			name:         "selected scene with playhead arrow",
			selIdx:       0,
			playhead:     2 * time.Second,
			selName:      "intro",
			otherName:    "secret",
			wantSelSeq:   bgCardActive + fgBlue + "▌",
			wantDotSeq:   bgCardActive + ansiBold + fgWhite + "▼ ",
			wantOtherSeq: bgHidden + fgRed + "▍",
		},
		{
			name:         "selected hidden with playhead arrow",
			selIdx:       1,
			playhead:     7 * time.Second,
			selName:      "secret",
			otherName:    "intro",
			wantSelSeq:   bgHiddenStrong + fgRed + "▌",
			wantDotSeq:   bgHiddenStrong + ansiBold + fgWhite + "▼ ",
			wantOtherSeq: bgCard + fgBlue + "▍",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			st := sampleState(doc)
			st.SelectedSpan = tc.selIdx
			st.Playhead = tc.playhead
			_, _, _, _, spans := docSnapshot(doc)

			layout := Layout{SpansPanel: Rect{X: 0, Y: 0, W: 38, H: 12}, Cols: 38, Rows: 12}
			var b strings.Builder
			var hits HitMap
			renderSpansPanel(&b, layout, st, spans, &hits)
			out := b.String()
			plain := ansi.Strip(out)
			grid := renderVirtualGrid(out, layout.Cols, layout.Rows, ' ')

			if strings.Contains(plain, "● ACTIVE") || strings.Contains(plain, "SELECTED") {
				t.Fatalf("spans panel must not render ACTIVE or SELECTED text, got %q", plain)
			}
			selRow := findRow(grid, tc.selName)
			if !strings.Contains(selRow, "▌") || !strings.Contains(selRow, "▼ ") {
				t.Fatalf("expected selected in-playhead row to show ▌ and ▼, got %q", selRow)
			}
			if !strings.Contains(out, tc.wantSelSeq) || !strings.Contains(out, tc.wantDotSeq) {
				t.Fatalf("missing expected selected highlight/arrow escape sequence")
			}
			otherRow := findRow(grid, tc.otherName)
			if !strings.Contains(otherRow, "▍") || !strings.Contains(out, tc.wantOtherSeq) {
				t.Fatalf("expected unselected row to use ▍ and unselected bg, got %q", otherRow)
			}
		})
	}

	t.Run("compact 1-row selected hidden card", func(t *testing.T) {
		st := sampleState(doc)
		st.SelectedSpan = 1
		st.Playhead = 7 * time.Second
		_, _, _, _, spans := docSnapshot(doc)

		layout := Layout{SpansPanel: Rect{X: 0, Y: 0, W: 38, H: 6}, Cols: 38, Rows: 6}
		var b strings.Builder
		var hits HitMap
		renderSpansPanel(&b, layout, st, spans, &hits)
		out := b.String()
		plain := ansi.Strip(out)

		if !strings.Contains(out, bgHiddenStrong+fgRed+"▌") {
			t.Fatalf("expected selected 1-row hidden card to use bgHiddenStrong and ▌ bar")
		}
		if !strings.Contains(plain, "▸ 02 H secret") || strings.Contains(plain, "● 02 H secret") {
			t.Fatalf("expected selected 1-row hidden card to use '▸ ' prefix only, got %q", plain)
		}
	})
}
