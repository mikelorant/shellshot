package edit

import (
	"bytes"
	"fmt"
	"image"
	"math"
	"strings"

	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/ansi/kitty"
	"github.com/mikelorant/shellshot/internal/replay"
	"github.com/mikelorant/shellshot/internal/snapshot"
)

const (
	defaultCellPxW = 9
	defaultCellPxH = 18

	kittyBufID1          = 1
	kittyBufID2          = 2
	kittyPlacementID     = 1
	kittyUncompressedMax = 1536 * 1024 // 1.5 MiB

	kittyProbeQuery = "\x1b_Gi=31,s=1,v=1,a=q,t=d,f=24;AAAA\x1b\\"
	da1Sentinel     = "\x1b[c"
)

// GraphicsMode selects how the editor viewport renders preview frames.
type GraphicsMode uint8

const (
	// GraphicsAuto probes the terminal for Kitty graphics and falls back to text.
	GraphicsAuto GraphicsMode = iota
	// GraphicsKitty forces Kitty graphics protocol output.
	GraphicsKitty
	// GraphicsText forces ANSI text fallback rendering.
	GraphicsText
)

// String returns the canonical CLI spelling for m.
func (m GraphicsMode) String() string {
	switch m {
	case GraphicsAuto:
		return "auto"
	case GraphicsKitty:
		return "kitty"
	case GraphicsText:
		return "text"
	default:
		return fmt.Sprintf("GraphicsMode(%d)", m)
	}
}

// ParseGraphicsMode parses a --graphics value ("auto", "kitty", or "text").
func ParseGraphicsMode(s string) (GraphicsMode, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "auto":
		return GraphicsAuto, nil
	case "kitty":
		return GraphicsKitty, nil
	case "text":
		return GraphicsText, nil
	default:
		return 0, fmt.Errorf("invalid graphics mode %q (want auto, kitty, or text)", s)
	}
}

// CellPixels is the pixel dimensions of a single terminal character cell.
type CellPixels struct {
	W int
	H int
}

// FitViewport computes the centered, aspect-ratio-preserving placement inside
// inner for an image of size imgW x imgH pixels, given terminal cell size cell.
// Returned placeX and placeY are 0-based terminal cell coordinates inside inner;
// placeCols and placeRows are the placement dimensions in cells; dstW and dstH
// are the scaled target pixel dimensions clamped to inner.
func FitViewport(imgW, imgH int, inner Rect, cell CellPixels) (placeX, placeY, placeCols, placeRows int, dstW, dstH int) {
	if imgW <= 0 || imgH <= 0 || inner.Empty() {
		return inner.X, inner.Y, 0, 0, 0, 0
	}
	if cell.W <= 0 {
		cell.W = defaultCellPxW
	}
	if cell.H <= 0 {
		cell.H = defaultCellPxH
	}

	vpPxW := inner.W * cell.W
	vpPxH := inner.H * cell.H
	scale := math.Min(float64(vpPxW)/float64(imgW), float64(vpPxH)/float64(imgH))
	drawW := float64(imgW) * scale
	drawH := float64(imgH) * scale

	placeCols = clampInt(int(math.Round(drawW/float64(cell.W))), 1, inner.W)
	placeRows = clampInt(int(math.Round(drawH/float64(cell.H))), 1, inner.H)
	placeX = inner.X + (inner.W-placeCols)/2
	placeY = inner.Y + (inner.H-placeRows)/2
	dstW = clampInt(int(math.Round(drawW)), 1, vpPxW)
	dstH = clampInt(int(math.Round(drawH)), 1, vpPxH)
	return placeX, placeY, placeCols, placeRows, dstW, dstH
}

// KittyViewport manages double-buffered Kitty graphics protocol frames so the
// previous image remains visible until the next frame finishes uploading.
type KittyViewport struct {
	inTmux   bool
	activeID int
	nextIdx  int
	ids      [2]int
}

// NewKittyViewport constructs a double-buffered KittyViewport. When inTmux is
// true, APC sequences are wrapped in tmux DCS passthrough and zlib compression
// is always enabled to keep passthrough bursts compact.
func NewKittyViewport(inTmux bool) *KittyViewport {
	return &KittyViewport{
		inTmux: inTmux,
		ids:    [2]int{kittyBufID1, kittyBufID2},
	}
}

func (v *KittyViewport) bufferIDs() [2]int {
	if v.ids[0] == 0 || v.ids[1] == 0 {
		return [2]int{kittyBufID1, kittyBufID2}
	}
	return v.ids
}

// RenderFrame positions the cursor inside inner, encodes img as chunked Kitty
// graphics APC sequences targeting the inactive buffer ID, and deletes the
// previous buffer ID (d=I) once the new frame completes.
func (v *KittyViewport) RenderFrame(img *image.RGBA, inner Rect, cell CellPixels) (string, error) {
	if img == nil || inner.Empty() {
		return "", nil
	}
	bounds := img.Bounds()
	imgW, imgH := bounds.Dx(), bounds.Dy()
	if imgW <= 0 || imgH <= 0 {
		return "", nil
	}

	placeX, placeY, placeCols, placeRows, _, _ := FitViewport(imgW, imgH, inner, cell)
	if placeCols <= 0 || placeRows <= 0 {
		return "", nil
	}

	ids := v.bufferIDs()
	nextID := ids[v.nextIdx%2]
	prevID := v.activeID

	var compression byte
	if v.inTmux || imgW*imgH*4 > kittyUncompressedMax {
		compression = kitty.Zlib
	}

	var b strings.Builder
	moveTo(&b, placeX, placeY)

	opts := &kitty.Options{
		Action:          kitty.TransmitAndPut,
		Quiet:           2,
		ID:              nextID,
		PlacementID:     kittyPlacementID,
		Format:          kitty.RGBA,
		ImageWidth:      imgW,
		ImageHeight:     imgH,
		Compression:     compression,
		Transmission:    kitty.Direct,
		Chunk:           true,
		Columns:         placeCols,
		Rows:            placeRows,
		DoNotMoveCursor: true,
	}
	if v.inTmux {
		opts.ChunkFormatter = wrapTmuxPassthrough
	}

	if err := kitty.EncodeGraphics(&b, img, opts); err != nil {
		return "", fmt.Errorf("encode kitty graphics frame: %w", err)
	}

	if prevID != 0 && prevID != nextID {
		b.WriteString(v.deleteImageSeq(prevID, true))
	}

	v.activeID = nextID
	v.nextIdx = (v.nextIdx + 1) % 2
	return b.String(), nil
}

// Hide emits a delete command for the active placement so text overlays such
// as modals or drawers render cleanly without z-fighting.
func (v *KittyViewport) Hide() string {
	if v.activeID == 0 {
		return ""
	}
	id := v.activeID
	v.activeID = 0
	return v.deleteImageSeq(id, false)
}

// ClearAll deletes all Kitty graphics placements and image data (a=d,d=A) on exit.
func (v *KittyViewport) ClearAll() string {
	v.activeID = 0
	seq := "\x1b_Ga=d,d=A,q=2\x1b\\"
	if v.inTmux {
		return wrapTmuxPassthrough(seq)
	}
	return seq
}

func (v *KittyViewport) deleteImageSeq(id int, free bool) string {
	del := 'i'
	if free {
		del = 'I'
	}
	seq := fmt.Sprintf("\x1b_Ga=d,d=%c,i=%d,q=2\x1b\\", del, id)
	if v.inTmux {
		return wrapTmuxPassthrough(seq)
	}
	return seq
}

// wrapTmuxPassthrough wraps a terminal escape sequence in tmux DCS passthrough,
// doubling every ESC byte inside the payload per the tmux specification.
func wrapTmuxPassthrough(seq string) string {
	return "\x1bPtmux;" + strings.ReplaceAll(seq, "\x1b", "\x1b\x1b") + "\x1b\\"
}

// EnvHintsKitty inspects environment variables via getenv to report whether the
// terminal likely supports the Kitty graphics protocol and whether it runs
// inside tmux.
func EnvHintsKitty(getenv func(string) string) (likelyKitty bool, inTmux bool) {
	if getenv == nil {
		return false, false
	}
	inTmux = getenv("TMUX") != ""

	if getenv("KITTY_WINDOW_ID") != "" ||
		getenv("GHOSTTY_RESOURCES_DIR") != "" ||
		getenv("WEZTERM_EXECUTABLE") != "" {
		likelyKitty = true
	}

	term := strings.ToLower(getenv("TERM"))
	if strings.Contains(term, "kitty") || strings.Contains(term, "ghostty") {
		likelyKitty = true
	}

	switch strings.ToLower(getenv("TERM_PROGRAM")) {
	case "kitty", "ghostty", "wezterm", "iterm.app":
		likelyKitty = true
	}
	return likelyKitty, inTmux
}

// ProbeSequence returns the 1x1 Kitty graphics query followed by a DA1 sentinel.
// When inTmux is true, the Kitty APC query is wrapped in tmux DCS passthrough.
func ProbeSequence(inTmux bool) string {
	query := kittyProbeQuery
	if inTmux {
		query = wrapTmuxPassthrough(query)
	}
	return query + da1Sentinel
}

// ParseProbeResponse reports whether resp contains a Kitty graphics OK reply
// (\x1b_G...;OK terminated by ST or BEL).
func ParseProbeResponse(resp []byte) bool {
	for {
		idx := bytes.Index(resp, []byte("\x1b_G"))
		if idx < 0 {
			return false
		}
		rest := resp[idx+3:]
		end := bytes.Index(rest, []byte("\x1b\\"))
		if bel := bytes.IndexByte(rest, '\x07'); bel >= 0 && (end < 0 || bel < end) {
			end = bel
		}
		if end < 0 {
			return false
		}
		if bytes.HasSuffix(rest[:end], []byte(";OK")) {
			return true
		}
		resp = rest[end:]
	}
}

// RenderTextPreview crops snap to fit inner and writes each row explicitly at
// its coordinates inside inner using styled ANSI output from replay.Render,
// clearing unused cells inside inner without overwriting surrounding borders.
func RenderTextPreview(snap snapshot.Snapshot, inner Rect) string {
	if inner.Empty() {
		return ""
	}

	var lines []string
	if len(snap.Lines) > 0 {
		cropped := replay.Crop(snap, inner.W, inner.H)
		rendered := replay.Render(cropped, replay.RenderOptions{
			Clear: false,
			Color: true,
		})
		lines = strings.Split(strings.TrimSuffix(rendered, "\n"), "\n")
	}

	var b strings.Builder
	for row := 0; row < inner.H; row++ {
		moveTo(&b, inner.X, inner.Y+row)
		if row < len(lines) {
			line := lines[row]
			w := ansi.StringWidth(line)
			if w > inner.W {
				line = ansi.Truncate(line, inner.W, "")
				w = ansi.StringWidth(line)
			}
			b.WriteString(line)
			if strings.Contains(line, "\x1b[") {
				b.WriteString(ansiReset)
			}
			if w < inner.W {
				b.WriteString(strings.Repeat(" ", inner.W-w))
			}
		} else {
			b.WriteString(strings.Repeat(" ", inner.W))
		}
	}
	return b.String()
}
