package edit

import (
	"strconv"
	"strings"
	"time"
)

// MouseButton identifies the button associated with a MouseEvent.
type MouseButton uint8

const (
	MouseButtonNone MouseButton = iota
	MouseButtonLeft
	MouseButtonMiddle
	MouseButtonRight
	MouseButtonWheelUp
	MouseButtonWheelDown
	MouseButtonWheelLeft
	MouseButtonWheelRight
)

// MouseAction classifies a pointer event decoded from SGR 1006 tracking.
type MouseAction uint8

const (
	MousePress MouseAction = iota
	MouseRelease
	MouseDrag
	MouseMove
	MouseWheelUp
	MouseWheelDown
	MouseWheelLeft
	MouseWheelRight
)

// MouseEvent represents one SGR 1006 mouse event in 0-based terminal cell
// coordinates.
type MouseEvent struct {
	X      int
	Y      int
	Button MouseButton
	Action MouseAction
	Shift  bool
	Alt    bool
	Ctrl   bool
}

// ParseSGRMouse decodes an SGR 1006 mouse sequence of the form "\x1b[<b;x;yM"
// (press/drag/wheel) or "\x1b[<b;x;ym" (release) into 0-based cell coordinates.
func ParseSGRMouse(seq string) (MouseEvent, bool) {
	if !strings.HasPrefix(seq, "\x1b[<") || len(seq) < 9 {
		return MouseEvent{}, false
	}
	final := seq[len(seq)-1]
	if final != 'M' && final != 'm' {
		return MouseEvent{}, false
	}
	body := seq[3 : len(seq)-1]
	p1 := strings.IndexByte(body, ';')
	if p1 <= 0 {
		return MouseEvent{}, false
	}
	p2 := strings.IndexByte(body[p1+1:], ';')
	if p2 <= 0 {
		return MouseEvent{}, false
	}
	p2 += p1 + 1
	if strings.IndexByte(body[p2+1:], ';') != -1 {
		return MouseEvent{}, false
	}

	b, err := strconv.Atoi(body[:p1])
	if err != nil || b < 0 {
		return MouseEvent{}, false
	}
	x1, err := strconv.Atoi(body[p1+1 : p2])
	if err != nil || x1 < 1 {
		return MouseEvent{}, false
	}
	y1, err := strconv.Atoi(body[p2+1:])
	if err != nil || y1 < 1 {
		return MouseEvent{}, false
	}

	ev := MouseEvent{
		X:     x1 - 1,
		Y:     y1 - 1,
		Shift: b&4 != 0,
		Alt:   b&8 != 0,
		Ctrl:  b&16 != 0,
	}

	motion := b&32 != 0
	wheel := b&64 != 0
	btnCode := b & 3

	if wheel {
		switch btnCode {
		case 0:
			ev.Button = MouseButtonWheelUp
			ev.Action = MouseWheelUp
		case 1:
			ev.Button = MouseButtonWheelDown
			ev.Action = MouseWheelDown
		case 2:
			ev.Button = MouseButtonWheelLeft
			ev.Action = MouseWheelLeft
		case 3:
			ev.Button = MouseButtonWheelRight
			ev.Action = MouseWheelRight
		}
		return ev, true
	}

	switch btnCode {
	case 0:
		ev.Button = MouseButtonLeft
	case 1:
		ev.Button = MouseButtonMiddle
	case 2:
		ev.Button = MouseButtonRight
	default:
		ev.Button = MouseButtonNone
	}

	if final == 'm' {
		ev.Action = MouseRelease
		return ev, true
	}
	if motion {
		if ev.Button == MouseButtonNone {
			ev.Action = MouseMove
		} else {
			ev.Action = MouseDrag
		}
		return ev, true
	}
	if ev.Button == MouseButtonNone {
		ev.Action = MouseRelease
		return ev, true
	}
	ev.Action = MousePress
	return ev, true
}

// DragKind identifies which interactive gesture currently owns the pointer.
type DragKind uint8

const (
	DragNone DragKind = iota
	DragPlayhead
	DragTrimIn
	DragTrimOut
	DragSelect
)

// DragState tracks an active pointer drag so continuous trim edits commit as a
// single coalesced undo entry on mouse release.
type DragState struct {
	Kind        DragKind
	Button      MouseButton
	StartX      int
	StartY      int
	LastX       int
	LastY       int
	Anchor      time.Duration
	HasSnapshot bool
	Before      State
	Label       string
}

// Active reports whether a drag gesture is currently in progress.
func (d *DragState) Active() bool {
	return d != nil && d.Kind != DragNone
}

// Begin starts a drag gesture, capturing doc.Snapshot() when doc != nil and
// label != "" so End commits one coalesced History entry for the whole drag.
func (d *DragState) Begin(kind DragKind, ev MouseEvent, anchor time.Duration, doc *Doc, label string) {
	*d = DragState{
		Kind:   kind,
		Button: ev.Button,
		StartX: ev.X,
		StartY: ev.Y,
		LastX:  ev.X,
		LastY:  ev.Y,
		Anchor: anchor,
		Label:  label,
	}
	if doc != nil && label != "" {
		d.Before = doc.Snapshot()
		d.HasSnapshot = true
	}
}

// Update records the latest pointer coordinates while a drag is active.
func (d *DragState) Update(ev MouseEvent) bool {
	if !d.Active() {
		return false
	}
	d.LastX = ev.X
	d.LastY = ev.Y
	return true
}

// End finishes the active drag, committing a single undo entry if a snapshot
// was captured and doc changed since Begin.
func (d *DragState) End(ev MouseEvent, doc *Doc, hist *History) (committed bool, label string, prevKind DragKind) {
	if !d.Active() {
		return false, "", DragNone
	}
	prevKind = d.Kind
	label = d.Label
	hasSnap := d.HasSnapshot
	before := d.Before
	*d = DragState{}

	if hasSnap && doc != nil && hist != nil && label != "" {
		committed = hist.Commit(doc, label, before)
	}
	return committed, label, prevKind
}

// Cancel clears the active drag without committing history.
func (d *DragState) Cancel() {
	*d = DragState{}
}
