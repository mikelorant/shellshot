package edit

import (
	"bytes"
	"fmt"
	"image"
	"math"
	"strconv"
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
	// GraphicsAuto probes the terminal for Kitty graphics and falls back to
	// half-block on truecolor terminals or ANSI text otherwise.
	GraphicsAuto GraphicsMode = iota
	// GraphicsKitty forces Kitty graphics protocol output.
	GraphicsKitty
	// GraphicsHalfBlock forces truecolor Unicode upper-half-block (▀) rendering.
	GraphicsHalfBlock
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
	case GraphicsHalfBlock:
		return "halfblock"
	case GraphicsText:
		return "text"
	default:
		return fmt.Sprintf("GraphicsMode(%d)", m)
	}
}

// ParseGraphicsMode parses a --graphics value ("auto", "kitty", "halfblock", or "text").
func ParseGraphicsMode(s string) (GraphicsMode, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "auto":
		return GraphicsAuto, nil
	case "kitty":
		return GraphicsKitty, nil
	case "halfblock", "half-block":
		return GraphicsHalfBlock, nil
	case "text":
		return GraphicsText, nil
	default:
		return 0, fmt.Errorf("invalid graphics mode %q (want auto, kitty, halfblock, or text)", s)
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
	case "kitty", "ghostty", "wezterm":
		likelyKitty = true
	}
	return likelyKitty, inTmux
}

// resolveAutoFallback picks the non-Kitty fallback mode for GraphicsAuto based
// on COLORTERM: truecolor/24bit terminals get GraphicsHalfBlock, others get
// GraphicsText.
func resolveAutoFallback(getenv func(string) string) GraphicsMode {
	if getenv == nil {
		return GraphicsText
	}
	switch strings.ToLower(strings.TrimSpace(getenv("COLORTERM"))) {
	case "truecolor", "24bit":
		return GraphicsHalfBlock
	default:
		return GraphicsText
	}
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

// RenderHalfBlockPreview scales img preserving aspect ratio centered inside
// inner (treating each terminal cell as 2 vertical pixels via Unicode
// upper-half-block '▀') and emits explicit row-positioned truecolor ANSI
// output. Unused letterbox/pillarbox cells inside inner are cleared with
// spaces so surrounding borders are never overwritten.
func RenderHalfBlockPreview(img *image.RGBA, inner Rect, cell CellPixels) string {
	if inner.Empty() {
		return ""
	}

	var (
		bounds    image.Rectangle
		placeX    int
		placeY    int
		placeCols int
		placeRows int
	)
	if img != nil {
		bounds = img.Bounds()
		if bounds.Dx() > 0 && bounds.Dy() > 0 {
			placeX, placeY, placeCols, placeRows, _, _ = FitViewport(bounds.Dx(), bounds.Dy(), inner, cell)
		}
	}

	dstW := placeCols
	dstH := placeRows * 2

	var b strings.Builder
	for r := 0; r < inner.H; r++ {
		y := inner.Y + r
		moveTo(&b, inner.X, y)
		if placeCols <= 0 || placeRows <= 0 || y < placeY || y >= placeY+placeRows {
			b.WriteString(strings.Repeat(" ", inner.W))
			continue
		}

		leftPad := placeX - inner.X
		if leftPad > 0 {
			b.WriteString(strings.Repeat(" ", leftPad))
		}

		imgRow := y - placeY
		writeHalfBlockImageRow(&b, img, bounds, dstW, dstH, placeCols, imgRow)

		rightPad := (inner.X + inner.W) - (placeX + placeCols)
		if rightPad > 0 {
			b.WriteString(strings.Repeat(" ", rightPad))
		}
	}
	return b.String()
}

func writeHalfBlockImageRow(b *strings.Builder, img *image.RGBA, bounds image.Rectangle, dstW, dstH, cols, imgRow int) {
	var (
		hasStyle bool
		prevFg   [3]uint8
		prevBg   [3]uint8
	)
	for c := 0; c < cols; c++ {
		tr, tg, tb := sampleBoxRGB(img, bounds, dstW, dstH, c, imgRow*2)
		br, bg, bb := sampleBoxRGB(img, bounds, dstW, dstH, c, imgRow*2+1)
		fg := [3]uint8{tr, tg, tb}
		bgc := [3]uint8{br, bg, bb}
		if !hasStyle || fg != prevFg {
			writeRGBSGR(b, '3', tr, tg, tb)
			prevFg = fg
		}
		if !hasStyle || bgc != prevBg {
			writeRGBSGR(b, '4', br, bg, bb)
			prevBg = bgc
		}
		hasStyle = true
		b.WriteRune('▀')
	}
	b.WriteString(ansiReset)
}

func sampleBoxRGB(img *image.RGBA, bounds image.Rectangle, dstW, dstH, dx, dy int) (uint8, uint8, uint8) {
	imgW, imgH := bounds.Dx(), bounds.Dy()
	x0 := dx * imgW / dstW
	x1 := (dx + 1) * imgW / dstW
	if x1 <= x0 {
		x1 = x0 + 1
	}
	if x1 > imgW {
		x1 = imgW
	}
	if x0 >= imgW {
		x0 = imgW - 1
	}

	y0 := dy * imgH / dstH
	y1 := (dy + 1) * imgH / dstH
	if y1 <= y0 {
		y1 = y0 + 1
	}
	if y1 > imgH {
		y1 = imgH
	}
	if y0 >= imgH {
		y0 = imgH - 1
	}

	var sumR, sumG, sumB, count uint64
	for sy := y0; sy < y1; sy++ {
		off := img.PixOffset(bounds.Min.X+x0, bounds.Min.Y+sy)
		for sx := x0; sx < x1; sx++ {
			sumR += uint64(img.Pix[off])
			sumG += uint64(img.Pix[off+1])
			sumB += uint64(img.Pix[off+2])
			off += 4
			count++
		}
	}
	if count == 0 {
		return 0, 0, 0
	}
	return uint8(sumR / count), uint8(sumG / count), uint8(sumB / count)
}

func writeRGBSGR(b *strings.Builder, layer byte, r, g, bl uint8) {
	var buf [24]byte
	p := append(buf[:0], '\x1b', '[', layer, '8', ';', '2', ';')
	p = strconv.AppendUint(p, uint64(r), 10)
	p = append(p, ';')
	p = strconv.AppendUint(p, uint64(g), 10)
	p = append(p, ';')
	p = strconv.AppendUint(p, uint64(bl), 10)
	p = append(p, 'm')
	b.Write(p)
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
