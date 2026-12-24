package edit

import (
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
		"[Save ^S]",
		"Preview (Kitty",
		"Spans (4)",
		"setup",
		"table",
		"redact",
		"summary",
		"[⏸ Pause]",
		"[1x]",
		"[↻ Loop]",
		"[H] Hide sel",
		"[U] Unhide",
		"Timeline (zoom 1.0x",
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
		"[Save ^S]",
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
