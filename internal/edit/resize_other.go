//go:build !darwin && !linux

package edit

import "os"

func notifyResize(chan<- os.Signal) func() {
	return func() {}
}

func queryWinsizePixels(*os.File) (cols, rows int, cell CellPixels, ok bool) {
	return 0, 0, CellPixels{W: defaultCellPxW, H: defaultCellPxH}, false
}
