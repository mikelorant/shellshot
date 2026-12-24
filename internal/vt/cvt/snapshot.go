package cvt

import (
	"image/color"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/mikelorant/shellshot/internal/snapshot"
)

// resetSynchronizedOutput is DECRST 2026, the end of a synchronized update.
var resetSynchronizedOutput = []byte("\x1b[?2026l")

// Snapshot copies the visible screen: exactly Rows lines of plain text, the
// styled spans and the non-single-cell runes (Widths) of those lines, the
// cursor and the title. See the package documentation for how blanks are
// trimmed. Spans is nil when no line has styling and Widths is nil when every
// rune is one cell. The result owns all of its memory.
func (t *terminal) Snapshot() (snapshot.Snapshot, error) {
	if t.closed {
		return snapshot.Snapshot{}, ErrClosed
	}

	// While synchronized output (mode 2026) is set, cvt serves a frozen copy
	// of the screen for up to a second. Reset the mode so the snapshot shows
	// the live screen, whatever the wall clock. The bytes go to the emulator
	// only, through Write so any reply is delivered before the cells are read.
	t.Write(resetSynchronizedOutput)

	lines := make([]string, t.rows)
	spans := make([][]snapshot.Span, t.rows)
	widths := make([][]snapshot.Wide, t.rows)
	styled, hasWide := false, false
	var runes []rune
	for y := range t.rows {
		var row rowLayout
		runes, row = t.readRow(y, runes[:0])
		lines[y] = string(runes[:row.keep])
		spans[y] = row.spans
		widths[y] = row.widths
		styled = styled || len(row.spans) > 0
		hasWide = hasWide || len(row.widths) > 0
	}
	if !styled {
		spans = nil
	}
	if !hasWide {
		widths = nil
	}

	pos := t.emu.CursorPosition()
	return snapshot.Snapshot{
		Cols:   t.cols,
		Rows:   t.rows,
		Lines:  lines,
		Spans:  spans,
		Widths: widths,
		Cursor: snapshot.Cursor{X: pos.X, Y: pos.Y, Visible: !t.emu.CursorHidden()},
		Title:  t.title,
	}, nil
}

// rowLayout is the rune-index layout of one row: its styled runs, the runes
// that do not occupy exactly one cell, and how many runes of the row's text to
// keep.
type rowLayout struct {
	spans  []snapshot.Span
	widths []snapshot.Wide
	keep   int
}

// readRow appends the text of row y to runes and returns it with the row's
// layout. Indexes are computed from the cells so they stay aligned with the
// text: a wide character's continuation cell adds no rune, an empty cell
// counts as one space, and a cell holding a multi-codepoint cluster counts one
// rune per codepoint. The text is not trimmed; layout.keep is the number of
// runes to keep, which is the text without its trailing spaces, or more when
// blank cells after it render something (see rendersOnBlank), in which case it
// ends after the last such cell. Spans and widths are clipped at keep.
func (t *terminal) readRow(y int, runes []rune) ([]rune, rowLayout) {
	var layout rowLayout
	visibleEnd := 0
	for x := 0; x < t.cols; x++ {
		cell := t.emu.CellAt(x, y)
		if cell == nil || (cell.Width == 0 && cell.Content == "") {
			continue
		}
		pos := len(runes)
		if cell.Content == "" {
			runes = append(runes, ' ')
		} else {
			runes = append(runes, []rune(cell.Content)...)
		}
		n := len(runes) - pos
		style := convertStyle(cell.Style)
		layout.spans = appendSpan(layout.spans, pos, pos+n, style)
		layout.widths = appendWides(layout.widths, pos, n, cell.Width)
		if rendersOnBlank(style) {
			visibleEnd = pos + n
		}
	}

	trimmed := len(runes)
	for trimmed > 0 && runes[trimmed-1] == ' ' {
		trimmed--
	}
	layout.keep = max(trimmed, visibleEnd)
	layout.spans = clipSpans(layout.spans, layout.keep)
	layout.widths = clipWides(layout.widths, layout.keep)
	return runes, layout
}

// convertStyle maps a cvt style to a snapshot.Style. The underline style and
// colour have no snapshot equivalent: any underline becomes Underline and its
// colour is dropped.
func convertStyle(s uv.Style) snapshot.Style {
	attrs := snapshot.Attr(0)
	for _, a := range [...]struct {
		on   bool
		attr snapshot.Attr
	}{
		{s.Attrs&uv.AttrBold != 0, snapshot.Bold},
		{s.Attrs&uv.AttrFaint != 0, snapshot.Faint},
		{s.Attrs&uv.AttrItalic != 0, snapshot.Italic},
		{s.Underline != uv.UnderlineStyleNone, snapshot.Underline},
		{s.Attrs&(uv.AttrBlink|uv.AttrRapidBlink) != 0, snapshot.Blink},
		{s.Attrs&uv.AttrReverse != 0, snapshot.Inverse},
		{s.Attrs&uv.AttrConceal != 0, snapshot.Invisible},
		{s.Attrs&uv.AttrStrikethrough != 0, snapshot.Strike},
	} {
		if a.on {
			attrs |= a.attr
		}
	}
	return snapshot.Style{Fg: convertColor(s.Fg), Bg: convertColor(s.Bg), Attrs: attrs}
}

// convertColor keeps the kind of a colour: basic and indexed colours stay
// palette entries and anything else is RGB.
func convertColor(c color.Color) snapshot.Color {
	switch c := c.(type) {
	case nil:
		return snapshot.Color{}
	case ansi.BasicColor:
		return snapshot.Color{Kind: snapshot.ColorPalette, Index: uint8(c)}
	case ansi.IndexedColor:
		return snapshot.Color{Kind: snapshot.ColorPalette, Index: uint8(c)}
	default:
		r, g, b, _ := c.RGBA()
		return snapshot.Color{Kind: snapshot.ColorRGB, R: uint8(r >> 8), G: uint8(g >> 8), B: uint8(b >> 8)}
	}
}

// rendersOnBlank reports whether a blank cell with style s looks different
// from an unstyled one: it has a background colour, or it is inverted,
// underlined or struck through. A foreground colour, bold, italic, faint and
// blink only change how a glyph looks, so they show nothing on a blank.
func rendersOnBlank(s snapshot.Style) bool {
	return s.Bg.Kind != snapshot.ColorDefault ||
		s.Attrs&(snapshot.Inverse|snapshot.Underline|snapshot.Strike) != 0
}

// appendSpan adds [start, end) with the given style to spans, merging it into
// the previous span when they touch and share a style. Empty ranges and the
// zero style add nothing.
func appendSpan(spans []snapshot.Span, start, end int, style snapshot.Style) []snapshot.Span {
	if start >= end || style.IsZero() {
		return spans
	}
	if n := len(spans); n > 0 && spans[n-1].End == start && spans[n-1].Style == style {
		spans[n-1].End = end
		return spans
	}
	return append(spans, snapshot.Span{Start: start, End: end, Style: style})
}

// appendWides records the runes of a cell of n runes starting at rune index
// pos that are not one cell wide: the first rune takes the cell's width and
// every further codepoint of a cluster is zero-width.
func appendWides(wides []snapshot.Wide, pos, n, width int) []snapshot.Wide {
	if width == 2 {
		wides = append(wides, snapshot.Wide{Rune: pos, Cells: 2})
	}
	for i := pos + 1; i < pos+n; i++ {
		wides = append(wides, snapshot.Wide{Rune: i, Cells: 0})
	}
	return wides
}

// clipSpans drops the parts of spans at or past limit.
func clipSpans(spans []snapshot.Span, limit int) []snapshot.Span {
	for len(spans) > 0 && spans[len(spans)-1].Start >= limit {
		spans = spans[:len(spans)-1]
	}
	if n := len(spans); n > 0 && spans[n-1].End > limit {
		spans[n-1].End = limit
	}
	if len(spans) == 0 {
		return nil
	}
	return spans
}

// clipWides drops the entries at or past limit.
func clipWides(wides []snapshot.Wide, limit int) []snapshot.Wide {
	for len(wides) > 0 && wides[len(wides)-1].Rune >= limit {
		wides = wides[:len(wides)-1]
	}
	if len(wides) == 0 {
		return nil
	}
	return wides
}
