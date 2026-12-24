package cvt_test

import (
	"bytes"
	"fmt"
	"image/color"
	"regexp"
	"strings"
	"testing"

	"github.com/mikelorant/shellshot/internal/render/theme"
	"github.com/mikelorant/shellshot/internal/snapshot"
	"github.com/mikelorant/shellshot/internal/vt"
	"github.com/mikelorant/shellshot/internal/vt/cvt"
)

// answering returns a terminal made by NewAnswering and what it has replied.
func answering(t *testing.T, cols, rows int) (vt.Terminal, *bytes.Buffer) {
	t.Helper()
	var got bytes.Buffer
	term, err := cvt.NewAnswering(func(p []byte) { got.Write(p) })(cols, rows)
	if err != nil {
		t.Fatalf("NewAnswering: %v", err)
	}
	t.Cleanup(func() { term.Close() })
	return term, &got
}

func oscColor(code int, c [3]uint8, term string, index ...string) string {
	return fmt.Sprintf("\x1b]%d;"+strings.Join(index, "")+"rgb:%02x%02x/%02x%02x/%02x%02x%s", code, c[0], c[0], c[1], c[1], c[2], c[2], term)
}

func TestAnsweringReplies(t *testing.T) {
	th := theme.Default()
	rgb := func(c color.RGBA) [3]uint8 { return [3]uint8{c.R, c.G, c.B} }
	fg, bg, cur := rgb(th.Foreground), rgb(th.Background), rgb(th.Cursor)
	red, green := rgb(th.Palette[1]), rgb(th.Palette[2])
	last := rgb(th.Resolve(snapshot.Color{Kind: snapshot.ColorPalette, Index: 255}, theme.Fg))

	// The expected bytes are cvt's own. Where ghostty answers differently the
	// ghostty bytes are given in a comment next to the case. The XTVERSION
	// reply carries cvt's version and is tested separately.
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{"cursor position", "abc\x1b[6n", "\x1b[1;4R"},
		{"cursor position after move", "\x1b[3;10H\x1b[6n", "\x1b[3;10R"},
		// ghostty: "\x1b[0n"
		{"status report", "\x1b[5n", "\x1b[?0n"},
		// ghostty: "\x1b[?1;1;1R" (with a page number)
		{"extended cursor position", "\x1b[?6n", "\x1b[?1;1R"},
		// ghostty ends it with ST, as the query was.
		{"foreground ST", "\x1b]10;?\x1b\\", oscColor(10, fg, "\a")},
		{"foreground BEL", "\x1b]10;?\a", oscColor(10, fg, "\a")},
		// ghostty ends it with ST, as the query was.
		{"background ST", "\x1b]11;?\x1b\\", oscColor(11, bg, "\a")},
		{"background BEL", "\x1b]11;?\a", oscColor(11, bg, "\a")},
		// ghostty ends it with ST, as the query was.
		{"cursor colour", "\x1b]12;?\x1b\\", oscColor(12, cur, "\a")},
		// ghostty ends it with ST, as the query was.
		{"palette ST", "\x1b]4;1;?\x1b\\", oscColor(4, red, "\a", "1;")},
		{"palette BEL", "\x1b]4;1;?\a", oscColor(4, red, "\a", "1;")},
		{"palette last entry", "\x1b]4;255;?\a", oscColor(4, last, "\a", "255;")},
		{"palette two entries", "\x1b]4;1;?;2;?\a", oscColor(4, red, "\a", "1;") + oscColor(4, green, "\a", "2;")},
		// ghostty: "\x1b[?62;22c"
		{"device attributes 1", "\x1b[c", "\x1b[?62;1;4;22;28c"},
		// ghostty: "\x1b[>1;0;0c"
		{"device attributes 2", "\x1b[>c", "\x1b[>1;10;0c"},
		// ghostty: "\x1bP!|00000000\x1b\\"
		{"device attributes 3 is not answered", "\x1b[=c", ""},
		// ghostty: the same
		{"colour scheme", "\x1b[?996n", "\x1b[?997;1n"},
		// ghostty: the same
		{"text area pixels", "\x1b[14t", "\x1b[4;64;160t"},
		// ghostty: the same
		{"cell pixels", "\x1b[16t", "\x1b[6;16;8t"},
		// ghostty: the same
		{"text area cells", "\x1b[18t", "\x1b[8;4;20t"},
		// ghostty does not answer CSI 15 t.
		{"screen pixels", "\x1b[15t", "\x1b[5;64;160t"},
		// ghostty does not answer CSI 19 t.
		{"screen cells", "\x1b[19t", "\x1b[9;4;20t"},
		// ghostty: the same
		{"kitty keyboard flags", "\x1b[?u", "\x1b[?0u"},
		// ghostty: the same
		{"kitty keyboard flags after push", "\x1b[>31u\x1b[?u", "\x1b[?31u"},
		// ghostty: the same
		{"kitty keyboard flags after set", "\x1b[=3;1u\x1b[?u", "\x1b[?3u"},
		// ghostty: the same
		{"kitty keyboard flags after pop", "\x1b[>1u\x1b[<u\x1b[?u", "\x1b[?0u"},
		{"mode report", "\x1b[?2004$p", "\x1b[?2004;2$y"},
		{"mode report ANSI", "\x1b[4$p", "\x1b[4;2$y"},
		// ghostty: "\x1b[?2027;1$y" (set, and it can be reset)
		{"mode report grapheme clustering", "\x1b[?2027$p", "\x1b[?2027;3$y"},
		{"setter is not answered", "\x1b]11;rgb:ff/00/00\x1b\\", ""},
		{"enquiry is not answered", "\x05", ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			term, got := answering(t, 20, 4)
			write(t, term, tc.input)
			if got.String() != tc.want {
				t.Errorf("replies = %q, want %q", got.String(), tc.want)
			}
		})
	}
}

// cvt names itself and its module version, which go.mod decides, so the
// reply is matched rather than compared. ghostty answers "\x1bP>|libghostty\x1b\\".
func TestAnsweringXTVERSION(t *testing.T) {
	term, got := answering(t, 20, 4)
	write(t, term, "\x1b[>0q")
	if want := regexp.MustCompile(`^\x1bP>\|cvt(\(v[^)]+\))?\x1b\\$`); !want.MatchString(got.String()) {
		t.Errorf("replies = %q, want a DCS > | cvt(version) ST", got.String())
	}
}

func TestAnsweringDoesNotChangeSnapshot(t *testing.T) {
	const input = "\x1b[31mred\x1b[0m \x1b[48;5;21mblue\x1b[0m plain\r\n\x1b[6n"
	plain := newTerminal(t, 20, 4)
	write(t, plain, input)
	term, _ := answering(t, 20, 4)
	write(t, term, input)
	if got, want := snap(t, term), snap(t, plain); !got.Equal(want) {
		t.Errorf("snapshot with replies = %+v, want %+v", got, want)
	}
}

func TestPlainTerminalDoesNotAnswer(t *testing.T) {
	// cvt.New has no reply sink: queries must be ignored without error.
	term := newTerminal(t, 20, 4)
	write(t, term, "\x1b[6n\x1b]11;?\x1b\\\x1b[c")
}
