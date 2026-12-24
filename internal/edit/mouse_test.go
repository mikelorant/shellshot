package edit

import (
	"testing"
	"time"
)

func TestParseSGRMouse(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		seq  string
		want MouseEvent
		ok   bool
	}{
		{
			name: "left press 0-based conversion",
			seq:  "\x1b[<0;12;5M",
			want: MouseEvent{X: 11, Y: 4, Button: MouseButtonLeft, Action: MousePress},
			ok:   true,
		},
		{
			name: "left release",
			seq:  "\x1b[<0;1;1m",
			want: MouseEvent{X: 0, Y: 0, Button: MouseButtonLeft, Action: MouseRelease},
			ok:   true,
		},
		{
			name: "right press with shift and ctrl",
			seq:  "\x1b[<22;40;10M", // 2 (right) + 4 (shift) + 16 (ctrl)
			want: MouseEvent{X: 39, Y: 9, Button: MouseButtonRight, Action: MousePress, Shift: true, Ctrl: true},
			ok:   true,
		},
		{
			name: "left drag motion",
			seq:  "\x1b[<32;25;8M", // 0 + 32 (motion)
			want: MouseEvent{X: 24, Y: 7, Button: MouseButtonLeft, Action: MouseDrag},
			ok:   true,
		},
		{
			name: "mouse move no button",
			seq:  "\x1b[<35;10;2M", // 3 (none) + 32 (motion)
			want: MouseEvent{X: 9, Y: 1, Button: MouseButtonNone, Action: MouseMove},
			ok:   true,
		},
		{
			name: "wheel up",
			seq:  "\x1b[<64;15;20M",
			want: MouseEvent{X: 14, Y: 19, Button: MouseButtonWheelUp, Action: MouseWheelUp},
			ok:   true,
		},
		{
			name: "wheel down with alt",
			seq:  "\x1b[<73;15;20M", // 64 + 8 (alt) + 1 (down)
			want: MouseEvent{X: 14, Y: 19, Button: MouseButtonWheelDown, Action: MouseWheelDown, Alt: true},
			ok:   true,
		},
		{
			name: "wheel left and right",
			seq:  "\x1b[<66;3;4M",
			want: MouseEvent{X: 2, Y: 3, Button: MouseButtonWheelLeft, Action: MouseWheelLeft},
			ok:   true,
		},
		{
			name: "wheel right",
			seq:  "\x1b[<67;3;4M",
			want: MouseEvent{X: 2, Y: 3, Button: MouseButtonWheelRight, Action: MouseWheelRight},
			ok:   true,
		},
		{name: "bad prefix", seq: "\x1b[0;1;1M", ok: false},
		{name: "zero x coord rejected", seq: "\x1b[<0;0;1M", ok: false},
		{name: "zero y coord rejected", seq: "\x1b[<0;1;0M", ok: false},
		{name: "missing field", seq: "\x1b[<0;1M", ok: false},
		{name: "extra field", seq: "\x1b[<0;1;2;3M", ok: false},
		{name: "bad final byte", seq: "\x1b[<0;1;1X", ok: false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, ok := ParseSGRMouse(tc.seq)
			if ok != tc.ok {
				t.Fatalf("ParseSGRMouse(%q) ok = %v, want %v (got %+v)", tc.seq, ok, tc.ok, got)
			}
			if ok && got != tc.want {
				t.Errorf("ParseSGRMouse(%q) = %+v, want %+v", tc.seq, got, tc.want)
			}
		})
	}
}

func TestDragStateCoalescesUndo(t *testing.T) {
	t.Parallel()

	doc := NewDoc(10*time.Second, nil, Trim{}, nil)
	hist := NewHistory(10)
	var drag DragState

	start := MouseEvent{X: 1, Y: 5, Button: MouseButtonLeft, Action: MousePress}
	drag.Begin(DragTrimIn, start, 0, doc, "trim in")
	if !drag.Active() {
		t.Fatal("expected drag to be active after Begin")
	}

	// Simulate several live drag updates mutating Trim.In directly.
	for i, x := range []int{4, 8, 12} {
		ev := MouseEvent{X: x, Y: 5, Button: MouseButtonLeft, Action: MouseDrag}
		if !drag.Update(ev) {
			t.Fatalf("Update %d returned false", i)
		}
		doc.SetTrimIn(time.Duration(i+1) * time.Second)
	}
	if hist.UndoLen() != 0 {
		t.Fatalf("UndoLen during drag = %d, want 0", hist.UndoLen())
	}

	committed, label, kind := drag.End(MouseEvent{X: 12, Y: 5, Button: MouseButtonLeft, Action: MouseRelease}, doc, hist)
	if !committed || label != "trim in" || kind != DragTrimIn {
		t.Fatalf("End() = (%v, %q, %v), want (true, %q, %v)", committed, label, kind, "trim in", DragTrimIn)
	}
	if drag.Active() {
		t.Fatal("expected drag inactive after End")
	}
	if hist.UndoLen() != 1 {
		t.Fatalf("UndoLen after End = %d, want 1", hist.UndoLen())
	}
	if !doc.Dirty() {
		t.Fatal("expected doc.Dirty() after committed trim drag")
	}

	// Undoing the single coalesced entry reverts Trim.In back to 0 and clears Dirty.
	if _, ok := hist.Undo(doc); !ok {
		t.Fatal("Undo returned false")
	}
	if doc.Trim.In != 0 {
		t.Errorf("Trim.In after undo = %v, want 0", doc.Trim.In)
	}
	if doc.Dirty() {
		t.Error("expected doc clean after undoing single coalesced drag")
	}

	// A no-op drag (no state change) must not push an undo entry.
	drag.Begin(DragTrimOut, start, 10*time.Second, doc, "trim out")
	committed, _, _ = drag.End(start, doc, hist)
	if committed {
		t.Error("expected no-op drag not to commit")
	}
	if hist.UndoLen() != 0 {
		t.Errorf("UndoLen after no-op drag = %d, want 0", hist.UndoLen())
	}
}
