package cvt_test

import (
	"testing"

	"github.com/mikelorant/shellshot/internal/snapshot"
)

func TestStyleMapping(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  snapshot.Style
	}{
		{"bold", "\x1b[1m", snapshot.Style{Attrs: snapshot.Bold}},
		{"faint", "\x1b[2m", snapshot.Style{Attrs: snapshot.Faint}},
		{"italic", "\x1b[3m", snapshot.Style{Attrs: snapshot.Italic}},
		{"underline", "\x1b[4m", snapshot.Style{Attrs: snapshot.Underline}},
		{"double underline", "\x1b[4:2m", snapshot.Style{Attrs: snapshot.Underline}},
		{"curly underline", "\x1b[4:3m", snapshot.Style{Attrs: snapshot.Underline}},
		{"dotted underline", "\x1b[4:4m", snapshot.Style{Attrs: snapshot.Underline}},
		{"dashed underline", "\x1b[4:5m", snapshot.Style{Attrs: snapshot.Underline}},
		{"underline colour is dropped", "\x1b[4;58;2;1;2;3m", snapshot.Style{Attrs: snapshot.Underline}},
		{"slow blink", "\x1b[5m", snapshot.Style{Attrs: snapshot.Blink}},
		{"rapid blink", "\x1b[6m", snapshot.Style{Attrs: snapshot.Blink}},
		{"inverse", "\x1b[7m", snapshot.Style{Attrs: snapshot.Inverse}},
		{"conceal", "\x1b[8m", snapshot.Style{Attrs: snapshot.Invisible}},
		{"strikethrough", "\x1b[9m", snapshot.Style{Attrs: snapshot.Strike}},
		{"all attributes", "\x1b[1;2;3;4;5;7;8;9m", snapshot.Style{
			Attrs: snapshot.Bold | snapshot.Faint | snapshot.Italic | snapshot.Underline |
				snapshot.Blink | snapshot.Inverse | snapshot.Invisible | snapshot.Strike}},
		{"normal fg", "\x1b[31m", snapshot.Style{Fg: pal(1)}},
		{"bright fg", "\x1b[91m", snapshot.Style{Fg: pal(9)}},
		{"normal bg", "\x1b[44m", snapshot.Style{Bg: pal(4)}},
		{"bright bg", "\x1b[104m", snapshot.Style{Bg: pal(12)}},
		{"256 fg", "\x1b[38;5;200m", snapshot.Style{Fg: pal(200)}},
		{"256 fg in the 16 range stays palette", "\x1b[38;5;3m", snapshot.Style{Fg: pal(3)}},
		{"256 bg", "\x1b[48;5;17m", snapshot.Style{Bg: pal(17)}},
		{"rgb fg", "\x1b[38;2;1;2;3m", snapshot.Style{Fg: rgb(1, 2, 3)}},
		{"rgb bg colon form", "\x1b[48:2::9:8:7m", snapshot.Style{Bg: rgb(9, 8, 7)}},
		{"rgb white stays rgb", "\x1b[38;2;255;255;255m", snapshot.Style{Fg: rgb(255, 255, 255)}},
		{"mixed", "\x1b[1;38;2;10;20;30;48;5;99m", snapshot.Style{
			Fg: rgb(10, 20, 30), Bg: pal(99), Attrs: snapshot.Bold}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			term := newTerminal(t, 20, 1)
			write(t, term, tc.input+"x\x1b[0my")

			s := snap(t, term)
			wantLines(t, s, 1, "xy")
			wantSpans(t, s, 0, snapshot.Span{Start: 0, End: 1, Style: tc.want})
		})
	}
}

func TestSGRResets(t *testing.T) {
	term := newTerminal(t, 30, 1)
	write(t, term, "\x1b[1;3;31;44ma\x1b[22mb\x1b[23mc\x1b[39md\x1b[49me")

	s := snap(t, term)
	wantLines(t, s, 1, "abcde")
	wantSpans(t, s, 0,
		snapshot.Span{Start: 0, End: 1, Style: snapshot.Style{Fg: pal(1), Bg: pal(4), Attrs: snapshot.Bold | snapshot.Italic}},
		snapshot.Span{Start: 1, End: 2, Style: snapshot.Style{Fg: pal(1), Bg: pal(4), Attrs: snapshot.Italic}},
		snapshot.Span{Start: 2, End: 3, Style: snapshot.Style{Fg: pal(1), Bg: pal(4)}},
		snapshot.Span{Start: 3, End: 4, Style: snapshot.Style{Bg: pal(4)}},
	)
}

func TestHyperlinkIsPlainText(t *testing.T) {
	term := newTerminal(t, 30, 1)
	write(t, term, "\x1b]8;;https://example.com\x1b\\link\x1b]8;;\x1b\\ text")

	s := snap(t, term)
	wantLines(t, s, 1, "link text")
	if s.Spans != nil {
		t.Errorf("Spans = %+v, want nil: the snapshot has no hyperlinks", s.Spans)
	}
}

func TestAlternateScreen(t *testing.T) {
	term := newTerminal(t, 20, 3)
	write(t, term, "main")
	write(t, term, "\x1b[?1049h\x1b[2J\x1b[Halt")
	wantLines(t, snap(t, term), 3, "alt")

	write(t, term, "\x1b[?1049l")
	s := snap(t, term)
	wantLines(t, s, 3, "main")
	if s.Cursor.X != 4 || s.Cursor.Y != 0 {
		t.Errorf("cursor after leaving the alternate screen = (%d,%d), want (4,0)", s.Cursor.X, s.Cursor.Y)
	}
}

func TestTitleSurvivesResizeAndIsReplaced(t *testing.T) {
	term := newTerminal(t, 20, 2)
	write(t, term, "\x1b]0;first\a")
	if got := snap(t, term).Title; got != "first" {
		t.Fatalf("Title = %q, want first", got)
	}
	if err := term.Resize(30, 4); err != nil {
		t.Fatal(err)
	}
	write(t, term, "\x1b]2;second\x1b\\")
	if got := snap(t, term).Title; got != "second" {
		t.Errorf("Title = %q, want second", got)
	}
}

func TestCursorAtLastColumn(t *testing.T) {
	term := newTerminal(t, 5, 2)
	write(t, term, "abcde")

	s := snap(t, term)
	wantLines(t, s, 2, "abcde")
	if s.Cursor.Y != 0 {
		t.Errorf("cursor Y = %d, want 0: the wrap is pending", s.Cursor.Y)
	}
	write(t, term, "f")
	wantLines(t, snap(t, term), 2, "abcde", "f")
}
