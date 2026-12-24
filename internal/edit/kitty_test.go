package edit

import (
	"fmt"
	"image"
	"image/color"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/mikelorant/shellshot/internal/snapshot"
)

func TestParseGraphicsMode(t *testing.T) {
	t.Parallel()

	valid := []struct {
		in   string
		want GraphicsMode
		str  string
	}{
		{"auto", GraphicsAuto, "auto"},
		{"AUTO", GraphicsAuto, "auto"},
		{"  auto  ", GraphicsAuto, "auto"},
		{"kitty", GraphicsKitty, "kitty"},
		{"Kitty", GraphicsKitty, "kitty"},
		{"halfblock", GraphicsHalfBlock, "halfblock"},
		{"HALFBLOCK", GraphicsHalfBlock, "halfblock"},
		{"half-block", GraphicsHalfBlock, "halfblock"},
		{"  half-block\t", GraphicsHalfBlock, "halfblock"},
		{"text", GraphicsText, "text"},
		{" TEXT\t", GraphicsText, "text"},
	}
	for _, tc := range valid {
		got, err := ParseGraphicsMode(tc.in)
		if err != nil {
			t.Errorf("ParseGraphicsMode(%q) unexpected error: %v", tc.in, err)
			continue
		}
		if got != tc.want {
			t.Errorf("ParseGraphicsMode(%q) = %v, want %v", tc.in, got, tc.want)
		}
		if got.String() != tc.str {
			t.Errorf("(%v).String() = %q, want %q", got, got.String(), tc.str)
		}
	}

	for _, bad := range []string{"", " ", "sixel", "iterm", "png"} {
		if _, err := ParseGraphicsMode(bad); err == nil {
			t.Errorf("ParseGraphicsMode(%q) succeeded, want error", bad)
		}
	}
}

func TestFitViewport(t *testing.T) {
	t.Parallel()

	cell := CellPixels{W: 10, H: 20}
	inner := Rect{X: 2, Y: 3, W: 80, H: 20} // 800 x 400 px

	t.Run("wide image letterboxed vertically", func(t *testing.T) {
		px, py, cols, rows, dstW, dstH := FitViewport(1600, 400, inner, cell)
		if cols != 80 || rows != 10 {
			t.Fatalf("size = %dx%d cells, want 80x10", cols, rows)
		}
		if px != inner.X || py != inner.Y+5 {
			t.Fatalf("pos = (%d,%d), want (%d,%d)", px, py, inner.X, inner.Y+5)
		}
		if dstW != 800 || dstH != 200 {
			t.Fatalf("dst = %dx%d px, want 800x200", dstW, dstH)
		}
	})

	t.Run("tall image pillarboxed horizontally", func(t *testing.T) {
		px, py, cols, rows, dstW, dstH := FitViewport(400, 800, inner, cell)
		if cols != 20 || rows != 20 {
			t.Fatalf("size = %dx%d cells, want 20x20", cols, rows)
		}
		if px != inner.X+30 || py != inner.Y {
			t.Fatalf("pos = (%d,%d), want (%d,%d)", px, py, inner.X+30, inner.Y)
		}
		if dstW != 200 || dstH != 400 {
			t.Fatalf("dst = %dx%d px, want 200x400", dstW, dstH)
		}
	})

	t.Run("exact fit fills inner", func(t *testing.T) {
		px, py, cols, rows, dstW, dstH := FitViewport(800, 400, inner, cell)
		if px != inner.X || py != inner.Y || cols != inner.W || rows != inner.H {
			t.Fatalf("got (%d,%d) %dx%d, want (%d,%d) %dx%d",
				px, py, cols, rows, inner.X, inner.Y, inner.W, inner.H)
		}
		if dstW != 800 || dstH != 400 {
			t.Fatalf("dst = %dx%d px, want 800x400", dstW, dstH)
		}
	})

	t.Run("zero and empty bounds", func(t *testing.T) {
		if _, _, c, r, dw, dh := FitViewport(0, 100, inner, cell); c != 0 || r != 0 || dw != 0 || dh != 0 {
			t.Fatalf("zero width returned non-zero size: %dx%d (%dx%d)", c, r, dw, dh)
		}
		if _, _, c, r, dw, dh := FitViewport(100, 0, inner, cell); c != 0 || r != 0 || dw != 0 || dh != 0 {
			t.Fatalf("zero height returned non-zero size: %dx%d (%dx%d)", c, r, dw, dh)
		}
		if _, _, c, r, dw, dh := FitViewport(100, 100, Rect{X: 1, Y: 2, W: 0, H: 5}, cell); c != 0 || r != 0 || dw != 0 || dh != 0 {
			t.Fatalf("empty rect returned non-zero size: %dx%d (%dx%d)", c, r, dw, dh)
		}
	})

	t.Run("tiny bounds clamp to 1x1", func(t *testing.T) {
		tiny := Rect{X: 4, Y: 5, W: 1, H: 1}
		px, py, cols, rows, dstW, dstH := FitViewport(1920, 1080, tiny, cell)
		if px != 4 || py != 5 || cols != 1 || rows != 1 {
			t.Fatalf("got (%d,%d) %dx%d, want (4,5) 1x1", px, py, cols, rows)
		}
		if dstW < 1 || dstH < 1 || dstW > cell.W || dstH > cell.H {
			t.Fatalf("dst = %dx%d out of tiny bounds", dstW, dstH)
		}
	})

	t.Run("zero cell pixels uses defaults", func(t *testing.T) {
		_, _, cols, rows, dstW, dstH := FitViewport(180, 180, Rect{W: 20, H: 10}, CellPixels{})
		if cols <= 0 || rows <= 0 || dstW <= 0 || dstH <= 0 {
			t.Fatalf("expected positive placement with default cell pixels, got %dx%d (%dx%d)", cols, rows, dstW, dstH)
		}
	})
}

func makeTestRGBA(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, color.RGBA{
				R: uint8((x * 7) % 256),
				G: uint8((y * 13) % 256),
				B: uint8((x + y) % 256),
				A: 255,
			})
		}
	}
	return img
}

var apcRe = regexp.MustCompile(`\x1b_G([^\x1b]*)\x1b\\`)

func TestKittyViewportRenderFrameAndDoubleBuffer(t *testing.T) {
	t.Parallel()

	vp := NewKittyViewport(false)
	inner := Rect{X: 2, Y: 4, W: 40, H: 10}
	cell := CellPixels{W: 10, H: 20}
	img := makeTestRGBA(80, 40) // > 4096 base64 bytes (80*40*4 = 12800 raw bytes)

	// Empty / nil safety.
	if out, err := vp.RenderFrame(nil, inner, cell); err != nil || out != "" {
		t.Fatalf("RenderFrame(nil) = (%q, %v), want (\"\", nil)", out, err)
	}
	if out, err := vp.RenderFrame(img, Rect{}, cell); err != nil || out != "" {
		t.Fatalf("RenderFrame(empty rect) = (%q, %v), want (\"\", nil)", out, err)
	}

	// Frame 1 -> buffer ID 1, no previous delete.
	frame1, err := vp.RenderFrame(img, inner, cell)
	if err != nil {
		t.Fatalf("frame1 error: %v", err)
	}
	px, py, cols, rows, _, _ := FitViewport(80, 40, inner, cell)
	wantCursor := fmt.Sprintf("\x1b[%d;%dH", py+1, px+1)
	if !strings.HasPrefix(frame1, wantCursor) {
		t.Fatalf("frame1 does not start with cursor move %q", wantCursor)
	}

	matches1 := apcRe.FindAllStringSubmatch(frame1, -1)
	if len(matches1) < 2 {
		t.Fatalf("frame1 expected multiple 4096-byte chunks, got %d APC sequences", len(matches1))
	}
	verifyChunkedAPC(t, matches1, 1, cols, rows, 80, 40)
	if strings.Contains(frame1, "a=d") {
		t.Fatalf("frame1 should not emit a delete sequence before a previous frame exists")
	}

	// Frame 2 -> buffer ID 2, deletes previous ID 1 with d=I AFTER upload.
	frame2, err := vp.RenderFrame(img, inner, cell)
	if err != nil {
		t.Fatalf("frame2 error: %v", err)
	}
	matches2 := apcRe.FindAllStringSubmatch(frame2, -1)
	if len(matches2) < 3 {
		t.Fatalf("frame2 expected upload chunks + delete, got %d APC sequences", len(matches2))
	}
	verifyChunkedAPC(t, matches2[:len(matches2)-1], 2, cols, rows, 80, 40)
	last2 := matches2[len(matches2)-1][1]
	if last2 != "a=d,d=I,i=1,q=2" {
		t.Fatalf("frame2 trailing delete = %q, want %q", last2, "a=d,d=I,i=1,q=2")
	}

	// Frame 3 -> alternates back to ID 1, deletes ID 2.
	frame3, err := vp.RenderFrame(img, inner, cell)
	if err != nil {
		t.Fatalf("frame3 error: %v", err)
	}
	matches3 := apcRe.FindAllStringSubmatch(frame3, -1)
	if !strings.Contains(matches3[0][1], "i=1") {
		t.Fatalf("frame3 header %q did not alternate back to i=1", matches3[0][1])
	}
	if got := matches3[len(matches3)-1][1]; got != "a=d,d=I,i=2,q=2" {
		t.Fatalf("frame3 trailing delete = %q, want %q", got, "a=d,d=I,i=2,q=2")
	}

	// Hide deletes active placement (d=i) and is idempotent.
	if got := vp.Hide(); got != "\x1b_Ga=d,d=i,i=1,q=2\x1b\\" {
		t.Fatalf("Hide() = %q, want %q", got, "\x1b_Ga=d,d=i,i=1,q=2\x1b\\")
	}
	if got := vp.Hide(); got != "" {
		t.Fatalf("second Hide() = %q, want empty", got)
	}

	// Frame after Hide does not emit redundant delete.
	frame4, err := vp.RenderFrame(img, inner, cell)
	if err != nil {
		t.Fatalf("frame4 error: %v", err)
	}
	if strings.Contains(frame4, "a=d") {
		t.Fatalf("frame after Hide should not emit a delete sequence")
	}

	// ClearAll deletes all images and placements.
	if got := vp.ClearAll(); got != "\x1b_Ga=d,d=A,q=2\x1b\\" {
		t.Fatalf("ClearAll() = %q, want %q", got, "\x1b_Ga=d,d=A,q=2\x1b\\")
	}
	if got := vp.Hide(); got != "" {
		t.Fatalf("Hide() after ClearAll() = %q, want empty", got)
	}
}

func verifyChunkedAPC(t *testing.T, matches [][]string, wantID, wantCols, wantRows, wantW, wantH int) {
	t.Helper()
	header, payload, ok := strings.Cut(matches[0][1], ";")
	if !ok {
		t.Fatalf("first APC missing ';' separator: %q", matches[0][1])
	}
	for _, want := range []string{
		"a=T",
		"q=2",
		"C=1",
		fmt.Sprintf("i=%d", wantID),
		"p=1",
		fmt.Sprintf("s=%d", wantW),
		fmt.Sprintf("v=%d", wantH),
		fmt.Sprintf("c=%d", wantCols),
		fmt.Sprintf("r=%d", wantRows),
		"m=1",
	} {
		if !containsOption(header, want) {
			t.Errorf("first APC header %q missing option %q", header, want)
		}
	}
	if len(payload) > 4096 {
		t.Errorf("first chunk payload length = %d, exceeds 4096", len(payload))
	}

	for idx := 1; idx < len(matches); idx++ {
		h, p, ok := strings.Cut(matches[idx][1], ";")
		if !ok {
			t.Fatalf("chunk %d missing ';' separator: %q", idx, matches[idx][1])
		}
		if len(p) > 4096 {
			t.Errorf("chunk %d payload length = %d, exceeds 4096", idx, len(p))
		}
		wantM := "m=1"
		if idx == len(matches)-1 {
			wantM = "m=0"
		}
		if !containsOption(h, wantM) {
			t.Errorf("chunk %d header %q missing %q", idx, h, wantM)
		}
	}
}

func containsOption(header, opt string) bool {
	for _, part := range strings.Split(header, ",") {
		if part == opt {
			return true
		}
	}
	return false
}

func TestKittyViewportTmuxPassthroughAndZlib(t *testing.T) {
	t.Parallel()

	vp := NewKittyViewport(true)
	img := makeTestRGBA(40, 20)
	inner := Rect{X: 0, Y: 0, W: 20, H: 10}
	cell := CellPixels{W: 10, H: 20}

	frame, err := vp.RenderFrame(img, inner, cell)
	if err != nil {
		t.Fatalf("RenderFrame error: %v", err)
	}
	// Strip initial cursor move before inspecting DCS envelopes.
	_, body, ok := strings.Cut(frame, "H")
	if !ok {
		t.Fatalf("frame missing cursor positioning CSI: %q", frame)
	}
	if !strings.HasPrefix(body, "\x1bPtmux;\x1b\x1b_G") {
		t.Fatalf("tmux frame does not start with DCS passthrough + doubled ESC: %q", body[:min(len(body), 40)])
	}
	if !strings.HasSuffix(body, "\x1b\x1b\\\x1b\\") {
		t.Fatalf("tmux frame does not end with doubled ST + DCS terminator")
	}
	if !strings.Contains(body, "o=z") {
		t.Fatalf("tmux frame should enable zlib compression (o=z)")
	}
	if strings.Contains(body, "\x1b_G") && strings.Count(body, "\x1b\x1b_G") != strings.Count(body, "\x1b_G") {
		t.Fatalf("found unwrapped APC sequence inside tmux frame")
	}
	if strings.Contains(body, "\x1b\x1b\x1b_G") {
		t.Fatalf("found triple ESC instead of double ESC in tmux frame")
	}

	hide := vp.Hide()
	wantHide := "\x1bPtmux;\x1b\x1b_Ga=d,d=i,i=1,q=2\x1b\x1b\\\x1b\\"
	if hide != wantHide {
		t.Fatalf("tmux Hide() = %q, want %q", hide, wantHide)
	}

	clearAll := vp.ClearAll()
	wantClear := "\x1bPtmux;\x1b\x1b_Ga=d,d=A,q=2\x1b\x1b\\\x1b\\"
	if clearAll != wantClear {
		t.Fatalf("tmux ClearAll() = %q, want %q", clearAll, wantClear)
	}
}

func TestKittyViewportLargeFrameUsesZlib(t *testing.T) {
	t.Parallel()

	vp := NewKittyViewport(false)
	// 640 * 640 * 4 = 1,638,400 bytes > 1.5 MiB threshold.
	img := image.NewRGBA(image.Rect(0, 0, 640, 640))
	frame, err := vp.RenderFrame(img, Rect{W: 40, H: 20}, CellPixels{W: 10, H: 20})
	if err != nil {
		t.Fatalf("RenderFrame error: %v", err)
	}
	matches := apcRe.FindAllStringSubmatch(frame, 1)
	if len(matches) == 0 {
		t.Fatalf("expected APC sequence in large frame")
	}
	header, _, _ := strings.Cut(matches[0][1], ";")
	if !containsOption(header, "o=z") {
		t.Fatalf("large frame header %q missing o=z compression", header)
	}
}

func TestEnvHintsKitty(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name      string
		env       map[string]string
		wantKitty bool
		wantTmux  bool
	}{
		{"empty", map[string]string{}, false, false},
		{"xterm", map[string]string{"TERM": "xterm-256color"}, false, false},
		{"term kitty", map[string]string{"TERM": "xterm-kitty"}, true, false},
		{"term ghostty", map[string]string{"TERM": "xterm-ghostty"}, true, false},
		{"kitty window id", map[string]string{"KITTY_WINDOW_ID": "1"}, true, false},
		{"ghostty dir", map[string]string{"GHOSTTY_RESOURCES_DIR": "/usr/share/ghostty"}, true, false},
		{"wezterm exec", map[string]string{"WEZTERM_EXECUTABLE": "/usr/bin/wezterm"}, true, false},
		{"term program ghostty", map[string]string{"TERM_PROGRAM": "ghostty"}, true, false},
		{"term program wezterm", map[string]string{"TERM_PROGRAM": "WezTerm"}, true, false},
		{"term program kitty", map[string]string{"TERM_PROGRAM": "kitty"}, true, false},
		{"term program iterm", map[string]string{"TERM_PROGRAM": "iTerm.app"}, false, false},
		{"tmux only", map[string]string{"TMUX": "/tmp/tmux-1000/default,123,0"}, false, true},
		{"kitty in tmux", map[string]string{"KITTY_WINDOW_ID": "2", "TMUX": "1"}, true, true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotKitty, gotTmux := EnvHintsKitty(func(k string) string { return tc.env[k] })
			if gotKitty != tc.wantKitty || gotTmux != tc.wantTmux {
				t.Fatalf("EnvHintsKitty = (%v, %v), want (%v, %v)",
					gotKitty, gotTmux, tc.wantKitty, tc.wantTmux)
			}
		})
	}

	if k, tm := EnvHintsKitty(nil); k || tm {
		t.Fatalf("EnvHintsKitty(nil) = (%v, %v), want (false, false)", k, tm)
	}
}

func TestProbeSequenceAndParseProbeResponse(t *testing.T) {
	t.Parallel()

	direct := ProbeSequence(false)
	if direct != "\x1b_Gi=31,s=1,v=1,a=q,t=d,f=24;AAAA\x1b\\\x1b[c" {
		t.Fatalf("ProbeSequence(false) = %q", direct)
	}

	tmuxSeq := ProbeSequence(true)
	if !strings.HasPrefix(tmuxSeq, "\x1bPtmux;\x1b\x1b_Gi=31,s=1,v=1,a=q,t=d,f=24;AAAA\x1b\x1b\\\x1b\\") {
		t.Fatalf("ProbeSequence(true) missing tmux passthrough wrapper: %q", tmuxSeq)
	}
	if !strings.HasSuffix(tmuxSeq, "\x1b[c") {
		t.Fatalf("ProbeSequence(true) missing DA1 sentinel: %q", tmuxSeq)
	}

	cases := []struct {
		name string
		resp string
		want bool
	}{
		{"ok reply", "\x1b_Gi=31;OK\x1b\\", true},
		{"ok reply with bel", "\x1b_Gi=31;OK\x07", true},
		{"ok reply followed by da1", "\x1b_Gi=31;OK\x1b\\\x1b[?62;22c", true},
		{"error then ok", "\x1b_Gi=1;EINVAL\x1b\\\x1b_Gi=31;OK\x1b\\", true},
		{"da1 only", "\x1b[?62;22c", false},
		{"error reply", "\x1b_Gi=31;EINVAL:unsupported\x1b\\\x1b[?62;22c", false},
		{"ok suffix mismatch", "\x1b_Gi=31;OK_NOT\x1b\\", false},
		{"unterminated ok", "\x1b_Gi=31;OK", false},
		{"empty", "", false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ParseProbeResponse([]byte(tc.resp)); got != tc.want {
				t.Fatalf("ParseProbeResponse(%q) = %v, want %v", tc.resp, got, tc.want)
			}
		})
	}
}

func TestResolveAutoFallback(t *testing.T) {
	t.Parallel()

	if got := resolveAutoFallback(nil); got != GraphicsText {
		t.Fatalf("nil getenv = %v, want %v", got, GraphicsText)
	}
	tests := []struct {
		colorterm string
		want      GraphicsMode
	}{
		{"", GraphicsText},
		{"256color", GraphicsText},
		{"truecolor", GraphicsHalfBlock},
		{"TRUECOLOR", GraphicsHalfBlock},
		{" 24bit ", GraphicsHalfBlock},
	}
	for _, tc := range tests {
		getenv := func(k string) string {
			if k == "COLORTERM" {
				return tc.colorterm
			}
			return ""
		}
		if got := resolveAutoFallback(getenv); got != tc.want {
			t.Errorf("resolveAutoFallback(COLORTERM=%q) = %v, want %v", tc.colorterm, got, tc.want)
		}
	}
}

func TestRenderHalfBlockPreview(t *testing.T) {
	t.Parallel()

	if got := RenderHalfBlockPreview(nil, Rect{}, CellPixels{W: 10, H: 20}); got != "" {
		t.Fatalf("empty inner returned %q, want empty", got)
	}

	const gridW, gridH = 12, 8
	inner := Rect{X: 1, Y: 1, W: 10, H: 6}
	cell := CellPixels{W: 10, H: 20}

	t.Run("nil image clears inner without overwriting borders", func(t *testing.T) {
		out := RenderHalfBlockPreview(nil, inner, cell)
		grid := applyPositionedOutput(t, gridW, gridH, out)
		for y := 0; y < gridH; y++ {
			for x := 0; x < gridW; x++ {
				want := '#'
				if inner.Contains(x, y) {
					want = ' '
				}
				if grid[y][x] != want {
					t.Fatalf("grid[%d][%d] = %q, want %q", y, x, grid[y][x], want)
				}
			}
		}
	})

	t.Run("exact truecolor halves dedupe SGR and preserve borders", func(t *testing.T) {
		// 100x120 matches inner (10x6 cells @ 10x20 px) with zero letterbox.
		// Top half pure red, bottom half pure blue.
		img := image.NewRGBA(image.Rect(0, 0, 100, 120))
		for y := 0; y < 120; y++ {
			c := color.RGBA{R: 255, G: 0, B: 0, A: 255}
			if y >= 60 {
				c = color.RGBA{R: 0, G: 0, B: 255, A: 255}
			}
			for x := 0; x < 100; x++ {
				img.SetRGBA(x, y, c)
			}
		}

		out := RenderHalfBlockPreview(img, inner, cell)
		for _, forbidden := range []string{"\x1b_G", "\x1b[K", "\x1b[J", "\r\n"} {
			if strings.Contains(out, forbidden) {
				t.Fatalf("output contains forbidden sequence %q", forbidden)
			}
		}
		if !strings.Contains(out, "\x1b[38;2;255;0;0m") || !strings.Contains(out, "\x1b[48;2;255;0;0m") {
			t.Fatalf("missing expected top red truecolor SGR sequences in %q", out)
		}
		if !strings.Contains(out, "\x1b[38;2;0;0;255m") || !strings.Contains(out, "\x1b[48;2;0;0;255m") {
			t.Fatalf("missing expected bottom blue truecolor SGR sequences in %q", out)
		}
		// Each solid row should emit each fg/bg SGR once (redundant codes skipped).
		if got := strings.Count(out, "\x1b[38;2;255;0;0m"); got != 3 {
			t.Errorf("top red fg SGR count = %d, want 3 (once per row)", got)
		}
		if got := strings.Count(out, "\x1b[0m"); got != inner.H {
			t.Errorf("row reset count = %d, want %d", got, inner.H)
		}

		grid := applyPositionedOutput(t, gridW, gridH, out)
		assertBordersIntact(t, grid, gridW, gridH)
		for r := 0; r < inner.H; r++ {
			got := string(grid[inner.Y+r][inner.X : inner.X+inner.W])
			want := strings.Repeat("▀", inner.W)
			if got != want {
				t.Errorf("row %d = %q, want %q", r, got, want)
			}
		}
	})

	t.Run("wide image letterboxed vertically clears unused rows", func(t *testing.T) {
		// 200x40 (5:1) inside 100x120 px -> 10x1 cells centered at y=inner.Y+2.
		img := image.NewRGBA(image.Rect(0, 0, 200, 40))
		for y := 0; y < 40; y++ {
			for x := 0; x < 200; x++ {
				img.SetRGBA(x, y, color.RGBA{R: 10, G: 200, B: 30, A: 255})
			}
		}

		out := RenderHalfBlockPreview(img, inner, cell)
		grid := applyPositionedOutput(t, gridW, gridH, out)
		assertBordersIntact(t, grid, gridW, gridH)
		for r := 0; r < inner.H; r++ {
			got := string(grid[inner.Y+r][inner.X : inner.X+inner.W])
			if r == 2 {
				if got != strings.Repeat("▀", inner.W) {
					t.Errorf("image row %d = %q, want half-blocks", r, got)
				}
			} else if got != strings.Repeat(" ", inner.W) {
				t.Errorf("letterbox row %d = %q, want spaces", r, got)
			}
		}
	})

	t.Run("tall image pillarboxed horizontally clears unused cols", func(t *testing.T) {
		// 40x240 (1:6) inside 100x120 px -> 2x6 cells centered at x=inner.X+4.
		img := image.NewRGBA(image.Rect(0, 0, 40, 240))
		for y := 0; y < 240; y++ {
			for x := 0; x < 40; x++ {
				img.SetRGBA(x, y, color.RGBA{R: 200, G: 100, B: 50, A: 255})
			}
		}

		out := RenderHalfBlockPreview(img, inner, cell)
		grid := applyPositionedOutput(t, gridW, gridH, out)
		assertBordersIntact(t, grid, gridW, gridH)
		wantRow := "    ▀▀    "
		for r := 0; r < inner.H; r++ {
			got := string(grid[inner.Y+r][inner.X : inner.X+inner.W])
			if got != wantRow {
				t.Errorf("row %d = %q, want %q", r, got, wantRow)
			}
		}
	})

	t.Run("sub-image with non-zero bounds min", func(t *testing.T) {
		parent := image.NewRGBA(image.Rect(0, 0, 10, 10))
		for y := 0; y < 10; y++ {
			for x := 0; x < 10; x++ {
				parent.SetRGBA(x, y, color.RGBA{R: 1, G: 2, B: 3, A: 255})
			}
		}
		sub := parent.SubImage(image.Rect(4, 4, 8, 8)).(*image.RGBA)
		for y := 4; y < 6; y++ {
			for x := 4; x < 8; x++ {
				sub.SetRGBA(x, y, color.RGBA{R: 12, G: 34, B: 56, A: 255})
			}
		}
		for y := 6; y < 8; y++ {
			for x := 4; x < 8; x++ {
				sub.SetRGBA(x, y, color.RGBA{R: 78, G: 90, B: 123, A: 255})
			}
		}
		out := RenderHalfBlockPreview(sub, Rect{X: 0, Y: 0, W: 2, H: 1}, CellPixels{W: 10, H: 20})
		if !strings.Contains(out, "\x1b[38;2;12;34;56m") || !strings.Contains(out, "\x1b[48;2;78;90;123m") {
			t.Fatalf("sub-image output missing expected colors: %q", out)
		}
	})
}

func assertBordersIntact(t *testing.T, grid [][]rune, w, h int) {
	t.Helper()
	for x := 0; x < w; x++ {
		if grid[0][x] != '#' || grid[h-1][x] != '#' {
			t.Fatalf("horizontal border overwritten at x=%d: top=%q bot=%q", x, grid[0][x], grid[h-1][x])
		}
	}
	for y := 0; y < h; y++ {
		if grid[y][0] != '#' || grid[y][w-1] != '#' {
			t.Fatalf("vertical border overwritten at y=%d: left=%q right=%q", y, grid[y][0], grid[y][w-1])
		}
	}
}

func TestRenderTextPreviewPreservesBorders(t *testing.T) {
	t.Parallel()

	if got := RenderTextPreview(snapshot.Snapshot{}, Rect{}); got != "" {
		t.Fatalf("empty inner returned %q, want empty", got)
	}

	// Build a 12x6 bordered grid filled with '#'.
	const gridW, gridH = 12, 6
	inner := Rect{X: 1, Y: 1, W: 10, H: 4}

	snap := snapshot.Snapshot{
		Cols: 20,
		Rows: 6,
		Lines: []string{
			"row0-0123456789abcdef",
			"row1-hello",
			"row2-world-truncated!",
			"row3-last",
			"row4-scroll-view",
			"row5-newest-line-end",
		},
		Spans: [][]snapshot.Span{
			nil,
			nil,
			nil,
			{{Start: 5, End: 9, Style: snapshot.Style{Fg: snapshot.Color{Kind: snapshot.ColorPalette, Index: 2}}}},
			nil,
			nil,
		},
	}

	out := RenderTextPreview(snap, inner)
	if strings.Contains(out, "\x1b[K") || strings.Contains(out, "\x1b[J") || strings.Contains(out, "\r\n") {
		t.Fatalf("RenderTextPreview emitted unsafe erase or CRLF sequence: %q", out)
	}
	if !strings.Contains(out, "\x1b[0m") {
		t.Fatalf("expected SGR reset for styled snapshot line")
	}

	grid := applyPositionedOutput(t, gridW, gridH, out)
	// Verify every border cell remained '#'.
	for x := 0; x < gridW; x++ {
		if grid[0][x] != '#' || grid[gridH-1][x] != '#' {
			t.Fatalf("horizontal border overwritten at x=%d: top=%q bot=%q", x, grid[0][x], grid[gridH-1][x])
		}
	}
	for y := 0; y < gridH; y++ {
		if grid[y][0] != '#' || grid[y][gridW-1] != '#' {
			t.Fatalf("vertical border overwritten at y=%d: left=%q right=%q", y, grid[y][0], grid[y][gridW-1])
		}
	}

	// Verify cropped newest 4 rows appear strictly inside inner (max 10 cols).
	wantRows := []string{
		"row2-world",
		"row3-last ",
		"row4-scrol",
		"row5-newes",
	}
	for i, want := range wantRows {
		got := string(grid[inner.Y+i][inner.X : inner.X+inner.W])
		if got != want {
			t.Errorf("inner row %d = %q, want %q", i, got, want)
		}
	}

	// Empty snapshot clears inner cells without overwriting borders.
	cleared := applyPositionedOutput(t, gridW, gridH, RenderTextPreview(snapshot.Snapshot{}, inner))
	for y := 0; y < gridH; y++ {
		for x := 0; x < gridW; x++ {
			want := '#'
			if inner.Contains(x, y) {
				want = ' '
			}
			if cleared[y][x] != want {
				t.Fatalf("cleared grid[%d][%d] = %q, want %q", y, x, cleared[y][x], want)
			}
		}
	}
}

func applyPositionedOutput(t *testing.T, w, h int, out string) [][]rune {
	t.Helper()
	grid := make([][]rune, h)
	for y := range grid {
		grid[y] = make([]rune, w)
		for x := range grid[y] {
			grid[y][x] = '#'
		}
	}

	row, col := 0, 0
	for i := 0; i < len(out); {
		if out[i] == '\x1b' && i+1 < len(out) && out[i+1] == '[' {
			end := strings.IndexAny(out[i+2:], "Hm")
			if end < 0 {
				t.Fatalf("unterminated CSI sequence at offset %d: %q", i, out[i:])
			}
			final := out[i+2+end]
			params := out[i+2 : i+2+end]
			if final == 'H' {
				parts := strings.Split(params, ";")
				if len(parts) != 2 {
					t.Fatalf("unexpected CUP sequence %q", out[i:i+2+end+1])
				}
				r, err1 := strconv.Atoi(parts[0])
				c, err2 := strconv.Atoi(parts[1])
				if err1 != nil || err2 != nil {
					t.Fatalf("bad CUP coords %q", params)
				}
				row, col = r-1, c-1
			}
			i += 2 + end + 1
			continue
		}
		plain := out[i:]
		if nextEsc := strings.IndexByte(plain, '\x1b'); nextEsc >= 0 {
			plain = plain[:nextEsc]
		}
		for _, r := range plain {
			if row < 0 || row >= h || col < 0 || col >= w {
				t.Fatalf("output wrote out of grid bounds at (%d,%d): %q", col, row, r)
			}
			grid[row][col] = r
			col += max(ansi.StringWidth(string(r)), 1)
		}
		i += len(plain)
	}
	return grid
}
