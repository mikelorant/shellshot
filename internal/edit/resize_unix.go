//go:build darwin || linux

package edit

import (
	"os"
	"os/signal"
	"syscall"

	"golang.org/x/sys/unix"
)

func notifyResize(ch chan<- os.Signal) func() {
	signal.Notify(ch, syscall.SIGWINCH)
	return func() { signal.Stop(ch) }
}

func queryWinsizePixels(f *os.File) (cols, rows int, cell CellPixels, ok bool) {
	ws, err := unix.IoctlGetWinsize(int(f.Fd()), unix.TIOCGWINSZ)
	if err != nil || ws == nil || ws.Col == 0 || ws.Row == 0 {
		return 0, 0, CellPixels{W: defaultCellPxW, H: defaultCellPxH}, false
	}
	cell = CellPixels{W: defaultCellPxW, H: defaultCellPxH}
	if ws.Xpixel > 0 && ws.Ypixel > 0 {
		if cw := int(ws.Xpixel) / int(ws.Col); cw > 0 {
			cell.W = cw
		}
		if ch := int(ws.Ypixel) / int(ws.Row); ch > 0 {
			cell.H = ch
		}
	}
	return int(ws.Col), int(ws.Row), cell, true
}
