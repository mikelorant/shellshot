package edit

import (
	"bytes"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// DefaultEscTimeout is the disambiguation delay used to separate a standalone
// ESC keypress from the start of a CSI/SS3 escape sequence (e.g. "\x1b[").
const DefaultEscTimeout = 25 * time.Millisecond

// InputKind identifies whether an InputEvent carries a key or mouse event.
type InputKind uint8

const (
	InputKey InputKind = iota
	InputMouse
)

// KeyKind identifies typed terminal keys understood by the editor.
type KeyKind uint8

const (
	KeyRune KeyKind = iota
	KeyEnter
	KeyEsc
	KeyTab
	KeyShiftTab
	KeyBackspace
	KeyDelete
	KeyUp
	KeyDown
	KeyLeft
	KeyRight
	KeyHome
	KeyEnd
	KeyCtrlC
	KeyCtrlS
	KeyCtrlZ
	KeyCtrlY
)

// InputEvent is one decoded keyboard or mouse input event.
type InputEvent struct {
	Kind  InputKind
	Key   KeyKind
	Rune  rune
	Shift bool
	Alt   bool
	Ctrl  bool
	Mouse MouseEvent
}

// InputDecoder decodes raw terminal byte streams into InputEvents, buffering
// incomplete escape, CSI, SGR 1006 mouse, and UTF-8 sequences across reads.
type InputDecoder struct {
	buf        []byte
	escTimeout time.Duration
}

// NewInputDecoder returns an InputDecoder using escTimeout for escape
// disambiguation (DefaultEscTimeout when <= 0).
func NewInputDecoder(escTimeout time.Duration) *InputDecoder {
	if escTimeout <= 0 {
		escTimeout = DefaultEscTimeout
	}
	return &InputDecoder{escTimeout: escTimeout}
}

// EscTimeout returns the configured escape disambiguation delay.
func (d *InputDecoder) EscTimeout() time.Duration {
	if d == nil || d.escTimeout <= 0 {
		return DefaultEscTimeout
	}
	return d.escTimeout
}

// HasPending reports whether incomplete bytes remain buffered awaiting either
// more input or Flush after EscTimeout.
func (d *InputDecoder) HasPending() bool {
	return len(d.buf) > 0
}

// Feed appends raw terminal bytes and returns every complete event decoded.
func (d *InputDecoder) Feed(p []byte) []InputEvent {
	if len(p) > 0 {
		d.buf = append(d.buf, p...)
	}
	var out []InputEvent
	for len(d.buf) > 0 {
		b := d.buf[0]
		if b == 0x1b {
			ev, consumed, needMore := parseEscapeSeq(d.buf)
			if needMore {
				break
			}
			d.buf = d.buf[consumed:]
			if ev != nil {
				out = append(out, *ev)
			}
			continue
		}
		if b < 0x80 {
			d.buf = d.buf[1:]
			if ev, ok := decodeASCIIByte(b); ok {
				out = append(out, ev)
			}
			continue
		}
		if !utf8.FullRune(d.buf) {
			break
		}
		r, size := utf8.DecodeRune(d.buf)
		d.buf = d.buf[size:]
		if r == utf8.RuneError && size == 1 {
			continue
		}
		out = append(out, InputEvent{Kind: InputKey, Key: KeyRune, Rune: r})
	}
	d.compact()
	return out
}

// Flush resolves any incomplete buffered prefix once EscTimeout has elapsed.
// A lone "\x1b" becomes KeyEsc; an unterminated "\x1b[" becomes KeyEsc plus
// KeyRune '[' so standalone '[' / ']' remain unambiguous even after ESC.
func (d *InputDecoder) Flush() []InputEvent {
	if len(d.buf) == 0 {
		return nil
	}
	var out []InputEvent
	for len(d.buf) > 0 {
		if d.buf[0] == 0x1b {
			ev, consumed, needMore := parseEscapeSeq(d.buf)
			if !needMore {
				d.buf = d.buf[consumed:]
				if ev != nil {
					out = append(out, *ev)
				}
				continue
			}
			// Incomplete escape sequence after timeout: emit KeyEsc and let
			// remaining bytes decode normally (e.g. '[' becomes KeyRune '[').
			d.buf = d.buf[1:]
			out = append(out, InputEvent{Kind: InputKey, Key: KeyEsc})
			continue
		}
		b := d.buf[0]
		if b < 0x80 {
			d.buf = d.buf[1:]
			if ev, ok := decodeASCIIByte(b); ok {
				out = append(out, ev)
			}
			continue
		}
		r, size := utf8.DecodeRune(d.buf)
		d.buf = d.buf[size:]
		if r != utf8.RuneError || size > 1 {
			out = append(out, InputEvent{Kind: InputKey, Key: KeyRune, Rune: r})
		}
	}
	d.buf = nil
	return out
}

func (d *InputDecoder) compact() {
	if len(d.buf) == 0 {
		d.buf = d.buf[:0]
		return
	}
	if cap(d.buf) > 256 && len(d.buf)*4 < cap(d.buf) {
		cp := make([]byte, len(d.buf))
		copy(cp, d.buf)
		d.buf = cp
	}
}

func decodeASCIIByte(b byte) (InputEvent, bool) {
	switch b {
	case 0x03: // Ctrl+C
		return InputEvent{Kind: InputKey, Key: KeyCtrlC, Ctrl: true}, true
	case 0x08, 0x7f: // BS / DEL
		return InputEvent{Kind: InputKey, Key: KeyBackspace}, true
	case 0x09: // Tab
		return InputEvent{Kind: InputKey, Key: KeyTab}, true
	case 0x0a, 0x0d: // LF / CR
		return InputEvent{Kind: InputKey, Key: KeyEnter}, true
	case 0x13: // Ctrl+S
		return InputEvent{Kind: InputKey, Key: KeyCtrlS, Ctrl: true}, true
	case 0x19: // Ctrl+Y
		return InputEvent{Kind: InputKey, Key: KeyCtrlY, Ctrl: true}, true
	case 0x1a: // Ctrl+Z
		return InputEvent{Kind: InputKey, Key: KeyCtrlZ, Ctrl: true}, true
	default:
		if b >= 0x20 && b <= 0x7e {
			return InputEvent{Kind: InputKey, Key: KeyRune, Rune: rune(b)}, true
		}
		return InputEvent{}, false
	}
}

func parseEscapeSeq(buf []byte) (ev *InputEvent, consumed int, needMore bool) {
	if len(buf) == 1 {
		return nil, 0, true
	}
	switch buf[1] {
	case '[':
		return parseCSI(buf)
	case 'O':
		return parseSS3(buf)
	default:
		// Alt + ASCII byte (Wait: if the user hit ESC then another key within
		// one read, treat ESC + printable/control byte as Alt+key).
		if inner, ok := decodeASCIIByte(buf[1]); ok {
			inner.Alt = true
			return &inner, 2, false
		}
		return &InputEvent{Kind: InputKey, Key: KeyEsc}, 1, false
	}
}

func parseSS3(buf []byte) (*InputEvent, int, bool) {
	if len(buf) < 3 {
		return nil, 0, true
	}
	var key KeyKind
	switch buf[2] {
	case 'A':
		key = KeyUp
	case 'B':
		key = KeyDown
	case 'C':
		key = KeyRight
	case 'D':
		key = KeyLeft
	case 'H':
		key = KeyHome
	case 'F':
		key = KeyEnd
	default:
		return nil, 3, false
	}
	return &InputEvent{Kind: InputKey, Key: key}, 3, false
}

func parseCSI(buf []byte) (*InputEvent, int, bool) {
	// Find CSI final byte in 0x40..0x7E starting at index 2.
	finalIdx := -1
	for i := 2; i < len(buf); i++ {
		c := buf[i]
		if c >= 0x40 && c <= 0x7e {
			finalIdx = i
			break
		}
		// Reject unexpected control bytes inside CSI so malformed streams recover.
		if c < 0x20 || c > 0x3f {
			return &InputEvent{Kind: InputKey, Key: KeyEsc}, 1, false
		}
	}
	if finalIdx == -1 {
		// Guard against runaway unterminated CSI buffers.
		if len(buf) > 64 {
			return &InputEvent{Kind: InputKey, Key: KeyEsc}, 1, false
		}
		return nil, 0, true
	}

	raw := buf[:finalIdx+1]
	final := buf[finalIdx]
	params := string(buf[2:finalIdx])

	// SGR 1006 mouse report: \x1b[<b;x;yM or m
	if bytes.HasPrefix(raw, []byte("\x1b[<")) {
		if m, ok := ParseSGRMouse(string(raw)); ok {
			return &InputEvent{Kind: InputMouse, Mouse: m}, len(raw), false
		}
		return nil, len(raw), false
	}

	// Shift+Tab: \x1b[Z
	if final == 'Z' && params == "" {
		return &InputEvent{Kind: InputKey, Key: KeyShiftTab, Shift: true}, len(raw), false
	}

	shift, alt, ctrl := parseCSIModifiers(params)

	var key KeyKind
	matched := true
	switch final {
	case 'A':
		key = KeyUp
	case 'B':
		key = KeyDown
	case 'C':
		key = KeyRight
	case 'D':
		key = KeyLeft
	case 'H':
		key = KeyHome
	case 'F':
		key = KeyEnd
	case '~':
		code := firstCSIParam(params)
		switch code {
		case 1, 7:
			key = KeyHome
		case 3:
			key = KeyDelete
		case 4, 8:
			key = KeyEnd
		default:
			matched = false
		}
	default:
		matched = false
	}
	if !matched {
		return nil, len(raw), false
	}
	return &InputEvent{
		Kind:  InputKey,
		Key:   key,
		Shift: shift,
		Alt:   alt,
		Ctrl:  ctrl,
	}, len(raw), false
}

func firstCSIParam(params string) int {
	if params == "" {
		return 0
	}
	head := params
	if i := strings.IndexByte(params, ';'); i >= 0 {
		head = params[:i]
	}
	n, err := strconv.Atoi(head)
	if err != nil {
		return 0
	}
	return n
}

func parseCSIModifiers(params string) (shift, alt, ctrl bool) {
	parts := strings.Split(params, ";")
	if len(parts) < 2 {
		return false, false, false
	}
	mod, err := strconv.Atoi(parts[len(parts)-1])
	if err != nil || mod <= 1 {
		return false, false, false
	}
	mask := mod - 1
	return mask&1 != 0, mask&2 != 0, mask&4 != 0
}
