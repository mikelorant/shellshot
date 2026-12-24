package cvt

import (
	"bytes"
	"errors"
	"fmt"

	emu "charm.land/cvt"

	"github.com/mikelorant/shellshot/internal/vt"
)

// ErrClosed is returned by every Terminal method called after Close.
var ErrClosed = errors.New("cvt: terminal is closed")

// maxDimension is the largest size New accepts, in cells (uint16).
const maxDimension = 1<<16 - 1

// barrier is written into the emulator's reply pipe after every Write and
// Resize of an answering terminal. The pipe is ordered and io.Pipe writes
// block until read, so once the drain goroutine has seen the barrier every
// reply produced before it has been delivered. It is an APC string, which
// the emulator never emits in a reply.
var barrier = []byte("\x1b_shellshot-barrier\x1b\\")

var _ vt.Factory = New

// Terminal is a vt.Terminal backed by a cvt emulator. The emulator sends
// replies to the program through an unbuffered pipe that must be read, so a
// goroutine drains it for the life of the terminal.
type Terminal struct {
	emu        *emu.Emulator
	cols, rows int
	title      string
	closed     bool

	// reply receives the emulator's replies; nil discards them.
	reply func([]byte)
	// synced is signalled by the drain goroutine each time it reaches a
	// barrier.
	synced  chan struct{}
	drained chan struct{}

	// While capturing, the drain goroutine appends what the emulator sends
	// to captured instead of passing it to reply. See encodeKey.
	capturing bool
	captured  []byte
}

// New creates a headless terminal of the given size in cells. It is a
// vt.Factory. Replies to the program's queries are discarded.
func New(cols, rows int) (vt.Terminal, error) {
	return newTerminal(cols, rows, nil)
}

// newTerminal is New with an optional reply sink; see NewAnswering.
func newTerminal(cols, rows int, reply func([]byte)) (vt.Terminal, error) {
	if err := checkSize(cols, rows); err != nil {
		return nil, err
	}

	t := &Terminal{
		emu:     emu.NewEmulator(cols, rows),
		cols:    cols,
		rows:    rows,
		reply:   reply,
		synced:  make(chan struct{}),
		drained: make(chan struct{}),
	}
	t.emu.SetCallbacks(emu.Callbacks{Title: func(title string) { t.title = title }})
	if reply != nil {
		setReplyDefaults(t.emu)
	}
	go t.drain()
	return t, nil
}

func checkSize(cols, rows int) error {
	if cols < 1 || cols > maxDimension || rows < 1 || rows > maxDimension {
		return fmt.Errorf("cvt: invalid size %dx%d: each dimension must be 1..%d", cols, rows, maxDimension)
	}
	return nil
}

// drain reads everything the emulator sends to the program, which would block
// Write at the first query otherwise. Replies go to t.reply in order; the
// bytes before each barrier are handed over before the barrier is signalled.
func (t *Terminal) drain() {
	defer close(t.drained)
	buf := make([]byte, 4096)
	var pending []byte
	for {
		n, err := t.emu.Read(buf)
		pending = append(pending, buf[:n]...)
		pending = t.deliver(pending)
		if err != nil {
			return
		}
	}
}

// deliver passes the replies in pending to t.reply, signals each barrier, and
// returns what it did not consume: a possible start of a barrier whose end has
// not been read yet.
func (t *Terminal) deliver(pending []byte) []byte {
	for {
		i := bytes.Index(pending, barrier)
		if i < 0 {
			break
		}
		t.send(pending[:i])
		pending = pending[i+len(barrier):]
		t.synced <- struct{}{}
	}
	keep := partialBarrier(pending)
	t.send(pending[:len(pending)-keep])
	return append(pending[:0], pending[len(pending)-keep:]...)
}

func (t *Terminal) send(p []byte) {
	switch {
	case len(p) == 0:
	case t.capturing:
		t.captured = append(t.captured, p...)
	case t.reply != nil:
		t.reply(p)
	}
}

// partialBarrier returns the length of the longest suffix of p that is a
// proper prefix of barrier.
func partialBarrier(p []byte) int {
	for n := min(len(p), len(barrier)-1); n > 0; n-- {
		if bytes.HasPrefix(barrier, p[len(p)-n:]) {
			return n
		}
	}
	return 0
}

// sync returns once every reply the emulator has produced so far has been
// delivered to t.reply. It does nothing when there is no reply sink.
func (t *Terminal) sync() {
	if t.reply != nil {
		t.flush()
	}
}

// flush returns once everything the emulator has sent so far has been
// delivered by the drain goroutine.
func (t *Terminal) flush() {
	if _, err := t.emu.InputPipe().Write(barrier); err != nil {
		return
	}
	<-t.synced
}

// encodeKey returns the bytes the emulator sends to the program for ev given
// its current modes, or nil if it sends none. emu.SendKey only writes them to
// the reply pipe, so they are captured from the drain goroutine between two
// flushes; the first keeps earlier replies out of them.
func (t *Terminal) encodeKey(ev emu.KeyPressEvent) []byte {
	t.flush()
	t.capturing = true
	t.emu.SendKey(ev)
	t.flush()
	t.capturing = false
	out := t.captured
	t.captured = nil
	return out
}

// Write feeds raw VT output to the terminal. It never fails on malformed
// input. For an answering terminal, every reply to a query in p has been
// delivered before Write returns.
func (t *Terminal) Write(p []byte) (int, error) {
	if t.closed {
		return 0, ErrClosed
	}
	n, err := t.emu.Write(p)
	t.sync()
	return n, err
}

// Resize changes the screen size in cells.
func (t *Terminal) Resize(cols, rows int) error {
	if t.closed {
		return ErrClosed
	}
	if err := checkSize(cols, rows); err != nil {
		return err
	}
	t.emu.Resize(cols, rows)
	t.sync()
	t.cols, t.rows = cols, rows
	return nil
}

// Close stops the drain goroutine and releases the emulator. It is safe to
// call more than once.
func (t *Terminal) Close() error {
	if t.closed {
		return nil
	}
	t.closed = true
	err := t.emu.Close()
	<-t.drained
	return err
}
