package edit

import "testing"

func TestInputDecoderKeysAndCSI(t *testing.T) {
	t.Parallel()

	dec := NewInputDecoder(0)
	input := []byte(
		"a[ ]" +
			"\r\t\x7f\x03\x13\x1a\x19" +
			"\x1b[A\x1b[B\x1b[C\x1b[D" +
			"\x1b[1;2C\x1b[1;2D" +
			"\x1b[H\x1b[F\x1b[3~\x1b[1~\x1b[4~" +
			"\x1b[Z" +
			"\x1b[<0;12;5M\x1b[<64;12;5M\x1b[<0;12;5m" +
			"é",
	)
	got := dec.Feed(input)
	if dec.HasPending() {
		t.Fatalf("unexpected pending bytes after complete stream")
	}

	want := []InputEvent{
		{Kind: InputKey, Key: KeyRune, Rune: 'a'},
		{Kind: InputKey, Key: KeyRune, Rune: '['},
		{Kind: InputKey, Key: KeyRune, Rune: ' '},
		{Kind: InputKey, Key: KeyRune, Rune: ']'},
		{Kind: InputKey, Key: KeyEnter},
		{Kind: InputKey, Key: KeyTab},
		{Kind: InputKey, Key: KeyBackspace},
		{Kind: InputKey, Key: KeyCtrlC, Ctrl: true},
		{Kind: InputKey, Key: KeyCtrlS, Ctrl: true},
		{Kind: InputKey, Key: KeyCtrlZ, Ctrl: true},
		{Kind: InputKey, Key: KeyCtrlY, Ctrl: true},
		{Kind: InputKey, Key: KeyUp},
		{Kind: InputKey, Key: KeyDown},
		{Kind: InputKey, Key: KeyRight},
		{Kind: InputKey, Key: KeyLeft},
		{Kind: InputKey, Key: KeyRight, Shift: true},
		{Kind: InputKey, Key: KeyLeft, Shift: true},
		{Kind: InputKey, Key: KeyHome},
		{Kind: InputKey, Key: KeyEnd},
		{Kind: InputKey, Key: KeyDelete},
		{Kind: InputKey, Key: KeyHome},
		{Kind: InputKey, Key: KeyEnd},
		{Kind: InputKey, Key: KeyShiftTab, Shift: true},
		{Kind: InputMouse, Mouse: MouseEvent{X: 11, Y: 4, Button: MouseButtonLeft, Action: MousePress}},
		{Kind: InputMouse, Mouse: MouseEvent{X: 11, Y: 4, Button: MouseButtonWheelUp, Action: MouseWheelUp}},
		{Kind: InputMouse, Mouse: MouseEvent{X: 11, Y: 4, Button: MouseButtonLeft, Action: MouseRelease}},
		{Kind: InputKey, Key: KeyRune, Rune: 'é'},
	}

	if len(got) != len(want) {
		t.Fatalf("decoded %d events, want %d\ngot:  %+v\nwant: %+v", len(got), len(want), got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("event[%d] = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestInputDecoderDisambiguatesEscapeAndBrackets(t *testing.T) {
	t.Parallel()

	t.Run("standalone left and right brackets emit immediately", func(t *testing.T) {
		t.Parallel()
		dec := NewInputDecoder(0)
		got := dec.Feed([]byte("["))
		if dec.HasPending() || len(got) != 1 || got[0].Key != KeyRune || got[0].Rune != '[' {
			t.Fatalf("Feed([) = %+v pending=%v, want single '[' rune", got, dec.HasPending())
		}
		got = dec.Feed([]byte("]"))
		if dec.HasPending() || len(got) != 1 || got[0].Key != KeyRune || got[0].Rune != ']' {
			t.Fatalf("Feed(]) = %+v pending=%v, want single ']' rune", got, dec.HasPending())
		}
	})

	t.Run("split CSI arrow waits for final byte", func(t *testing.T) {
		t.Parallel()
		dec := NewInputDecoder(0)
		if got := dec.Feed([]byte("\x1b")); len(got) != 0 || !dec.HasPending() {
			t.Fatalf("after ESC: got=%+v pending=%v, want empty & pending", got, dec.HasPending())
		}
		if got := dec.Feed([]byte("[")); len(got) != 0 || !dec.HasPending() {
			t.Fatalf("after ESC[: got=%+v pending=%v, want empty & pending", got, dec.HasPending())
		}
		got := dec.Feed([]byte("C"))
		if dec.HasPending() || len(got) != 1 || got[0].Key != KeyRight {
			t.Fatalf("after C: got=%+v pending=%v, want single KeyRight", got, dec.HasPending())
		}
	})

	t.Run("flush lone ESC emits KeyEsc", func(t *testing.T) {
		t.Parallel()
		dec := NewInputDecoder(0)
		if got := dec.Feed([]byte("\x1b")); len(got) != 0 || !dec.HasPending() {
			t.Fatalf("expected pending ESC")
		}
		got := dec.Flush()
		if dec.HasPending() || len(got) != 1 || got[0].Key != KeyEsc {
			t.Fatalf("Flush() = %+v pending=%v, want single KeyEsc", got, dec.HasPending())
		}
	})

	t.Run("flush ESC followed by bracket emits Esc then bracket rune", func(t *testing.T) {
		t.Parallel()
		dec := NewInputDecoder(0)
		if got := dec.Feed([]byte("\x1b[")); len(got) != 0 || !dec.HasPending() {
			t.Fatalf("expected pending ESC[")
		}
		got := dec.Flush()
		if dec.HasPending() || len(got) != 2 || got[0].Key != KeyEsc || got[1].Rune != '[' {
			t.Fatalf("Flush() = %+v pending=%v, want [Esc, '[']", got, dec.HasPending())
		}
	})

	t.Run("split SGR mouse sequence buffers across chunks", func(t *testing.T) {
		t.Parallel()
		dec := NewInputDecoder(0)
		if got := dec.Feed([]byte("\x1b[<32;1")); len(got) != 0 || !dec.HasPending() {
			t.Fatalf("expected pending mouse seq")
		}
		got := dec.Feed([]byte("0;20M"))
		want := InputEvent{Kind: InputMouse, Mouse: MouseEvent{X: 9, Y: 19, Button: MouseButtonLeft, Action: MouseDrag}}
		if dec.HasPending() || len(got) != 1 || got[0] != want {
			t.Fatalf("got=%+v pending=%v, want %+v", got, dec.HasPending(), want)
		}
	})
}
