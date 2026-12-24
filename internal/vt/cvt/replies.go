package cvt

import (
	"image/color"

	emu "charm.land/cvt"

	"github.com/mikelorant/shellshot/internal/render/theme"
	"github.com/mikelorant/shellshot/internal/snapshot"
	"github.com/mikelorant/shellshot/internal/vt"
)

// NewAnswering returns a vt.Factory for terminals that answer the queries a
// program makes of its terminal. Every reply is passed to reply in order, and
// all the replies a Write (or Resize) produces have been passed to it before
// that call returns. reply runs on a goroutine of the terminal's own, one call
// at a time, so it needs no locking against Write, but it must not block for
// long and must not call back into the terminal. The bytes are only valid for
// the duration of the call.
//
// The replies are cvt's own: whatever the version of cvt in go.mod answers.
// The colours, the cell size and the colour scheme come from the default theme.
func NewAnswering(reply func([]byte)) vt.Factory {
	return func(cols, rows int) (vt.Terminal, error) {
		return newTerminal(cols, rows, reply)
	}
}

// Nominal cell size in pixels. cvt only uses it for size reports (CSI 14, 15
// and 16 t and in-band resize reports), which shellshot does not render; its
// own default is 10x20.
const (
	cellWidthPx  = 8
	cellHeightPx = 16
)

// setReplyDefaults makes the default theme's colours the emulator's defaults,
// which is what colour queries report (and, through the background, the colour
// scheme report), and sets the cell size that size reports use. The screen
// itself still holds symbolic colours, so snapshots are unaffected.
func setReplyDefaults(e *emu.Emulator) {
	e.SetCellSize(cellWidthPx, cellHeightPx)
	th := theme.Default()
	e.SetDefaultForegroundColor(th.Foreground)
	e.SetDefaultBackgroundColor(th.Background)
	e.SetDefaultCursorColor(th.Cursor)
	for i := range 256 {
		var c color.Color = th.Resolve(snapshot.Color{Kind: snapshot.ColorPalette, Index: uint8(i)}, theme.Fg)
		e.SetIndexedColor(i, c)
	}
}
