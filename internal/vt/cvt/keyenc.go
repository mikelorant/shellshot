package cvt

import (
	"errors"
	"fmt"
	"unicode/utf8"

	emu "charm.land/cvt"

	"github.com/mikelorant/shellshot/internal/script/keys"
	"github.com/mikelorant/shellshot/internal/vt"
)

// ErrEncoderClosed is returned by every KeyEncoder method called after Close.
var ErrEncoderClosed = errors.New("cvt: key encoder is closed")

// KeyEncoder turns key chords and typed text into the bytes a program running
// in a Terminal expects on its input. Chords follow the terminal's modes as
// they are when Encode is called (application cursor keys, the Kitty keyboard
// protocol, ...), so vim, less or fish switching modes between two presses is
// handled.
//
// A KeyEncoder is bound to the Terminal it was created for and is NOT safe for
// concurrent use. It must be used from the goroutine that writes to the
// terminal (the session loop), and only after all pending program output has
// been written to it.
type KeyEncoder struct {
	term   *terminal
	closed bool
}

// NewKeyEncoder creates the key encoder for t, which must be a terminal made
// by New or NewAnswering. It holds no resources of its own.
func NewKeyEncoder(t vt.Terminal) (*KeyEncoder, error) {
	term, ok := t.(*terminal)
	if !ok || term == nil {
		return nil, fmt.Errorf("cvt: key encoder needs a terminal made by cvt.New, got %T", t)
	}
	if term.closed {
		return nil, ErrClosed
	}
	return &KeyEncoder{term: term}, nil
}

// Encode returns the bytes that pressing c sends, given the terminal's current
// modes. The result is a fresh slice owned by the caller.
//
// A nil result with a nil error means cvt sends no bytes for the chord, as for
// ctrl+tab or ctrl+esc. The shellshot script driver (lazyKeys.Encode in
// internal/cli) turns that into an error, so the press fails with a KeyEncode
// script error instead of sending nothing.
//
// It returns ErrClosed if the terminal is closed and ErrEncoderClosed if the
// encoder is.
func (k *KeyEncoder) Encode(c keys.Chord) ([]byte, error) {
	if err := k.usable(); err != nil {
		return nil, err
	}
	entry, ok := keyTable[c.Key]
	if !ok {
		return nil, fmt.Errorf("cvt: cannot encode key %d: not a script key", c.Key)
	}
	mods, ok := nativeMods(c.Mods)
	if !ok {
		return nil, fmt.Errorf("cvt: cannot encode %q: unknown modifier bits %#x", c, uint8(c.Mods))
	}

	ev := emu.KeyPressEvent{Code: entry.code, Mod: mods}
	if entry.typed != 0 && typesText(c.Mods) {
		typed := entry.typed
		if c.Mods&keys.ModShift != 0 {
			typed = entry.shifted
			ev.ShiftedCode = entry.shifted
		}
		ev.Text = string(typed)
	}
	if out := k.term.encodeKey(ev); len(out) > 0 {
		return out, nil
	}
	return nil, nil
}

// typesText reports whether a printable key pressed with mods carries the text
// it types. cvt needs it for Shift, to send "A" for shift+a, and for alt+shift,
// to send ESC A. Ctrl never types text, and plain alt sends the key with an ESC
// prefix without it.
func typesText(mods keys.Mods) bool {
	return mods&keys.ModCtrl == 0 && (mods&keys.ModAlt == 0 || mods&keys.ModShift != 0)
}

// EncodeText returns the bytes that typing s sends: its UTF-8, the same in
// every terminal mode, with each newline sent as Enter (CR, 0x0D). "\r\n"
// counts as one newline. An empty s gives nil, nil. The result is a fresh
// slice. s must be valid UTF-8.
func (k *KeyEncoder) EncodeText(s string) ([]byte, error) {
	if err := k.usable(); err != nil {
		return nil, err
	}
	if !utf8.ValidString(s) {
		return nil, fmt.Errorf("cvt: cannot type %q: invalid UTF-8", s)
	}
	if s == "" {
		return nil, nil
	}
	out := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		switch {
		case s[i] == '\r' && i+1 < len(s) && s[i+1] == '\n':
			// Drop the CR of "\r\n"; the LF after it becomes the CR.
		case s[i] == '\n':
			out = append(out, '\r')
		default:
			out = append(out, s[i])
		}
	}
	return out, nil
}

// Close marks the encoder closed. It is safe to call more than once.
func (k *KeyEncoder) Close() { k.closed = true }

func (k *KeyEncoder) usable() error {
	if k.closed {
		return ErrEncoderClosed
	}
	if k.term.closed {
		return ErrClosed
	}
	return nil
}
