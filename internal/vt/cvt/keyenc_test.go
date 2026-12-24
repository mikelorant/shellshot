package cvt_test

import (
	"bytes"
	"errors"
	"slices"
	"testing"

	"github.com/mikelorant/shellshot/internal/script/keys"
	"github.com/mikelorant/shellshot/internal/vt"
	"github.com/mikelorant/shellshot/internal/vt/cvt"
)

const (
	escAppCursorOn      = "\x1b[?1h"  // DECSET 1: application cursor keys (DECCKM)
	escKittyPush1       = "\x1b[>1u"  // push Kitty keyboard flags = disambiguate
	escKittyPushAll     = "\x1b[>31u" // push every Kitty flag
	escModifyOtherKeys2 = "\x1b[>4;2m"
)

// newTerminalAndEncoder returns a terminal after feeding it setup, and the key
// encoder bound to it.
func newTerminalAndEncoder(t *testing.T, setup string) (vt.Terminal, *cvt.KeyEncoder) {
	t.Helper()
	tm := newTerminal(t, 20, 4)
	if setup != "" {
		write(t, tm, setup)
	}
	return tm, newEncoder(t, tm)
}

func newEncoder(t *testing.T, tm vt.Terminal) *cvt.KeyEncoder {
	t.Helper()
	enc, err := cvt.NewKeyEncoder(tm)
	if err != nil {
		t.Fatalf("NewKeyEncoder: %v", err)
	}
	t.Cleanup(enc.Close)
	return enc
}

func mustChord(t *testing.T, text string) keys.Chord {
	t.Helper()
	c, err := keys.Parse(text)
	if err != nil {
		t.Fatalf("keys.Parse(%q): %v", text, err)
	}
	return c
}

// TestKeyEncoderEncodeVerifiedTable holds the bytes of
// docs/research/script-format.md §6.3. cvt sends the same as ghostty for every
// one of these chords.
func TestKeyEncoderEncodeVerifiedTable(t *testing.T) {
	rows := []struct {
		chord                     string
		normal, appCursor, kitty1 string
	}{
		{"enter", "\r", "\r", "\r"},
		{"tab", "\t", "\t", "\t"},
		{"shift+tab", "\x1b[Z", "\x1b[Z", "\x1b[9;2u"},
		{"esc", "\x1b", "\x1b", "\x1b[27u"},
		{"backspace", "\x7f", "\x7f", "\x7f"},
		{"space", " ", " ", " "},
		{"up", "\x1b[A", "\x1bOA", "\x1b[A"},
		{"down", "\x1b[B", "\x1bOB", "\x1b[B"},
		{"left", "\x1b[D", "\x1bOD", "\x1b[D"},
		{"right", "\x1b[C", "\x1bOC", "\x1b[C"},
		{"home", "\x1b[H", "\x1bOH", "\x1b[H"},
		{"end", "\x1b[F", "\x1bOF", "\x1b[F"},
		{"pageup", "\x1b[5~", "\x1b[5~", "\x1b[5~"},
		{"pagedown", "\x1b[6~", "\x1b[6~", "\x1b[6~"},
		{"delete", "\x1b[3~", "\x1b[3~", "\x1b[3~"},
		{"insert", "\x1b[2~", "\x1b[2~", "\x1b[2~"},
		{"f1", "\x1bOP", "\x1bOP", "\x1b[P"},
		{"f5", "\x1b[15~", "\x1b[15~", "\x1b[15~"},
		{"f12", "\x1b[24~", "\x1b[24~", "\x1b[24~"},
		{"ctrl+c", "\x03", "\x03", "\x1b[99;5u"},
		{"ctrl+d", "\x04", "\x04", "\x1b[100;5u"},
		{"ctrl+a", "\x01", "\x01", "\x1b[97;5u"},
		{"alt+s", "\x1bs", "\x1bs", "\x1b[115;3u"},
		{"alt+enter", "\x1b\r", "\x1b\r", "\x1b[13;3u"},
		{"ctrl+alt+delete", "\x1b[3;7~", "\x1b[3;7~", "\x1b[3;7~"},
		{"shift+up", "\x1b[1;2A", "\x1b[1;2A", "\x1b[1;2A"},
		{"ctrl+left", "\x1b[1;5D", "\x1b[1;5D", "\x1b[1;5D"},
	}
	modes := []struct {
		name  string
		setup string
		want  func(i int) string
	}{
		{"normal", "", func(i int) string { return rows[i].normal }},
		{"application cursor", escAppCursorOn, func(i int) string { return rows[i].appCursor }},
		{"kitty disambiguate", escKittyPush1, func(i int) string { return rows[i].kitty1 }},
	}
	for _, mode := range modes {
		t.Run(mode.name, func(t *testing.T) {
			_, enc := newTerminalAndEncoder(t, mode.setup)
			for i, r := range rows {
				got, err := enc.Encode(mustChord(t, r.chord))
				if err != nil {
					t.Errorf("%s: %v", r.chord, err)
					continue
				}
				if want := mode.want(i); string(got) != want {
					t.Errorf("%s: got %q, want %q", r.chord, got, want)
				}
			}
		})
	}
}

// The bytes cvt sends that ghostty does not, for a sample of the chords in the
// script grammar. The ghostty bytes are in the comments. Where cvt follows
// xterm (shift+a is "A", ctrl+i is a tab) ghostty sends a CSI-u or a lowercase
// letter; where cvt has no encoding it sends nothing (see
// TestKeyEncoderSendsNothingFor).
func TestKeyEncoderDiffersFromGhostty(t *testing.T) {
	tests := []struct {
		setup, chord, want string
	}{
		// legacy
		{"", "shift+a", "A"},                // ghostty: "a"
		{"", "shift+1", "!"},                // ghostty: "1"
		{"", "alt+shift+a", "\x1bA"},        // ghostty: "\x1ba"
		{"", "alt+shift+1", "\x1b!"},        // ghostty: "\x1b1"
		{"", "ctrl+i", "\t"},                // ghostty: "\x1b[105;5u"
		{"", "ctrl+m", "\r"},                // ghostty: "\x1b[109;5u"
		{"", "ctrl+enter", "\r"},            // ghostty: "\x1b[27;5;13~"
		{"", "shift+enter", "\r"},           // ghostty: "\x1b[27;2;13~"
		{"", "alt+shift+tab", "\x1b\x1b[Z"}, // ghostty: "\x1b[27;4;9~"
		{"", "ctrl+alt+backspace", "\b"},    // ghostty: "\x1b\b"
		{"", "ctrl+f3", "\x1b[1;5R"},        // ghostty: "\x1b[13;5~"
		{"", "shift+f3", "\x1b[1;2R"},       // ghostty: "\x1b[13;2~"
		// application cursor keys: the same differences as in legacy
		{escAppCursorOn, "shift+a", "A"},         // ghostty: "a"
		{escAppCursorOn, "ctrl+f3", "\x1b[1;5R"}, // ghostty: "\x1b[13;5~"
		// kitty disambiguate: shift+<key> is the text it types
		{escKittyPush1, "shift+a", "A"},     // ghostty: "\x1b[97;2u"
		{escKittyPush1, "shift+space", " "}, // ghostty: "\x1b[32;2u"
		{escKittyPush1, "shift+1", "!"},     // ghostty: "\x1b[49;2u"
		// kitty with every flag: cvt reports the shifted key and the text
		{escKittyPushAll, "shift+a", "\x1b[97:65;2;65u"}, // ghostty: "\x1b[97;2;97u"
		// modifyOtherKeys 2: the sequence carries the shifted character
		{escModifyOtherKeys2, "shift+a", "\x1b[27;2;65~"},           // ghostty: "\x1b[27;2;97~"
		{escModifyOtherKeys2, "ctrl+alt+backspace", "\x1b[27;7;8~"}, // ghostty: "\x1b[27;7;127~"
	}
	for _, tc := range tests {
		_, enc := newTerminalAndEncoder(t, tc.setup)
		got, err := enc.Encode(mustChord(t, tc.chord))
		if err != nil {
			t.Errorf("setup %q: %s: %v", tc.setup, tc.chord, err)
			continue
		}
		if string(got) != tc.want {
			t.Errorf("setup %q: %s: got %q, want %q", tc.setup, tc.chord, got, tc.want)
		}
	}
}

// legacyNothing are the chords cvt sends nothing for in the legacy and
// application cursor modes. ghostty sends something for each: "\x1b[27;5;9~"
// for ctrl+tab, "\x1b[27;5;27~" for ctrl+esc, "\x1b[27;2;27~" for shift+esc,
// "\x7f" for shift+backspace, "\x1b[27;7;9~" for ctrl+alt+tab, "\x1b[27;4;27~"
// for alt+shift+esc, "\x1b\x7f" for alt+shift+backspace, and the bare digit
// ("0") for ctrl+0, ESC and the digit for ctrl+alt+1.
var legacyNothing = []string{
	"ctrl+tab", "ctrl+alt+tab", "ctrl+shift+tab", "ctrl+alt+shift+tab",
	"ctrl+esc", "ctrl+alt+esc", "shift+esc", "ctrl+shift+esc", "alt+shift+esc", "ctrl+alt+shift+esc",
	"shift+backspace", "alt+shift+backspace",
	"ctrl+0", "ctrl+1", "ctrl+9", "ctrl+alt+0", "ctrl+alt+1", "ctrl+alt+9",
	"ctrl+shift+0", "ctrl+shift+1", "ctrl+shift+9", "ctrl+alt+shift+0", "ctrl+alt+shift+1", "ctrl+alt+shift+9",
}

// Encode returns nil, nil for the chords cvt has no encoding for, and does so
// only in the legacy modes: the kitty and modifyOtherKeys modes encode them.
func TestKeyEncoderSendsNothingFor(t *testing.T) {
	var modes = []struct {
		name, setup string
		nothing     bool
	}{
		{"normal", "", true},
		{"application cursor", escAppCursorOn, true},
		{"kitty disambiguate", escKittyPush1, false},
		{"kitty all flags", escKittyPushAll, false},
		{"modifyOtherKeys 2", escModifyOtherKeys2, false},
	}
	for _, mode := range modes {
		t.Run(mode.name, func(t *testing.T) {
			_, enc := newTerminalAndEncoder(t, mode.setup)
			var none []string
			for _, mods := range []string{"", "ctrl+", "alt+", "shift+", "ctrl+alt+", "ctrl+shift+", "alt+shift+", "ctrl+alt+shift+"} {
				for _, name := range keys.Names() {
					got, err := enc.Encode(mustChord(t, mods+name))
					if err != nil {
						t.Errorf("%s: %v", mods+name, err)
					}
					if got == nil {
						none = append(none, mods+name)
					} else if len(got) == 0 {
						t.Errorf("%s: got empty non-nil %q", mods+name, got)
					}
				}
			}
			want := legacyNothing
			if !mode.nothing {
				want = nil
			}
			if slices.Compare(slices.Sorted(slices.Values(none)), slices.Sorted(slices.Values(want))) != 0 {
				t.Errorf("chords with no bytes:\n got %q\nwant %q", none, want)
			}
		})
	}
}

// Alternating chords on one encoder must not leak state from the previous one.
func TestKeyEncoderEncodeIsRepeatable(t *testing.T) {
	for _, setup := range []string{"", escAppCursorOn, escKittyPush1, escKittyPushAll, escModifyOtherKeys2} {
		_, enc := newTerminalAndEncoder(t, setup)
		for _, mods := range []string{"", "ctrl+", "alt+", "shift+", "ctrl+alt+shift+"} {
			for _, name := range keys.Names() {
				fresh := mustChord(t, mods+name)
				first, err := enc.Encode(fresh)
				if err != nil {
					t.Errorf("setup %q: %s: %v", setup, mods+name, err)
					continue
				}
				// Encode something else in between, then again: same bytes.
				if _, err := enc.Encode(mustChord(t, "alt+z")); err != nil {
					t.Fatal(err)
				}
				again, err := enc.Encode(fresh)
				if err != nil || !bytes.Equal(again, first) {
					t.Errorf("setup %q: %s: second encode %q, %v; first %q", setup, mods+name, again, err, first)
				}
			}
		}
	}
}

// A mode change written to the terminal between two encodes is seen by the
// second one.
func TestKeyEncoderFollowsTerminalModes(t *testing.T) {
	tm, enc := newTerminalAndEncoder(t, "")
	up := mustChord(t, "up")
	steps := []struct{ write, want string }{
		{"", "\x1b[A"},
		{"\x1b[?1h", "\x1bOA"},
		{"\x1b[?1l", "\x1b[A"},
		{"\x1b[?1h", "\x1bOA"},
		{"\x1b[>1u", "\x1b[A"}, // kitty overrides DECCKM
		{"\x1b[<u", "\x1bOA"},
	}
	for _, s := range steps {
		if s.write != "" {
			write(t, tm, s.write)
		}
		got, err := enc.Encode(up)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != s.want {
			t.Errorf("after %q: got %q, want %q", s.write, got, s.want)
		}
	}
}

// Kitty flags are a stack: pop restores the previous mode.
func TestKeyEncoderKittyPushPop(t *testing.T) {
	tm, enc := newTerminalAndEncoder(t, escKittyPush1)
	esc := mustChord(t, "esc")
	if got, _ := enc.Encode(esc); string(got) != "\x1b[27u" {
		t.Errorf("kitty pushed: got %q", got)
	}
	write(t, tm, "\x1b[<u")
	if got, _ := enc.Encode(esc); string(got) != "\x1b" {
		t.Errorf("kitty popped: got %q", got)
	}
}

// Kitty disambiguate wins over DECCKM: with both set, cursor keys use CSI, not SS3.
func TestKeyEncoderKittyOverridesApplicationCursor(t *testing.T) {
	_, enc := newTerminalAndEncoder(t, escAppCursorOn+escKittyPush1)
	for chord, want := range map[string]string{
		"up":     "\x1b[A",
		"home":   "\x1b[H",
		"f1":     "\x1b[P",
		"ctrl+c": "\x1b[99;5u",
	} {
		if got, _ := enc.Encode(mustChord(t, chord)); string(got) != want {
			t.Errorf("%s: got %q, want %q", chord, got, want)
		}
	}
}

// Replies the program has already provoked are not mixed into a key's bytes,
// and the key's bytes are not passed to the reply sink.
func TestKeyEncoderOnAnsweringTerminal(t *testing.T) {
	var replies bytes.Buffer
	tm, err := cvt.NewAnswering(func(p []byte) { replies.Write(p) })(20, 4)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { tm.Close() })
	enc := newEncoder(t, tm)

	write(t, tm, "\x1b[6n") // DSR 6: cursor position
	if got := replies.String(); got != "\x1b[1;1R" {
		t.Fatalf("reply to the query = %q", got)
	}
	replies.Reset()

	for _, chord := range []string{"up", "ctrl+c", "ctrl+tab", "esc"} {
		got, err := enc.Encode(mustChord(t, chord))
		if err != nil {
			t.Fatal(err)
		}
		want := map[string]string{"up": "\x1b[A", "ctrl+c": "\x03", "esc": "\x1b"}[chord]
		if string(got) != want {
			t.Errorf("%s: got %q, want %q", chord, got, want)
		}
	}
	if replies.Len() != 0 {
		t.Errorf("key bytes reached the reply sink: %q", replies.String())
	}

	write(t, tm, "\x1b[6n")
	if got := replies.String(); got != "\x1b[1;1R" {
		t.Errorf("reply after keys = %q", got)
	}
}

// A reply still pending on a terminal that discards replies does not end up in
// the bytes of the next key.
func TestKeyEncoderIgnoresDiscardedReplies(t *testing.T) {
	tm, enc := newTerminalAndEncoder(t, "")
	for range 50 {
		write(t, tm, "\x1b[6n\x1b[c")
		got, err := enc.Encode(mustChord(t, "up"))
		if err != nil || string(got) != "\x1b[A" {
			t.Fatalf("Encode(up) = %q, %v", got, err)
		}
	}
}

func TestKeyEncoderEncodeText(t *testing.T) {
	tests := []struct{ in, want string }{
		{"a", "a"},
		{"Hello, World!", "Hello, World!"},
		{"é", "\xc3\xa9"},
		{"世界", "\xe4\xb8\x96\xe7\x95\x8c"},
		{"😀", "\xf0\x9f\x98\x80"},
		{"naïve café 世界 😀", "na\xc3\xafve caf\xc3\xa9 \xe4\xb8\x96\xe7\x95\x8c \xf0\x9f\x98\x80"},
		{"ls\n", "ls\r"},
		{"a\r\nb\n\nc", "a\rb\r\rc"},
		{"tab\there", "tab\there"},
		{" ", " "},
		{string(bytes.Repeat([]byte("x"), 300)), string(bytes.Repeat([]byte("x"), 300))},
	}
	for _, setup := range []string{"", escAppCursorOn, escKittyPushAll} {
		_, enc := newTerminalAndEncoder(t, setup)
		for _, tc := range tests {
			got, err := enc.EncodeText(tc.in)
			if err != nil {
				t.Errorf("setup %q: EncodeText(%q): %v", setup, tc.in, err)
				continue
			}
			if string(got) != tc.want {
				t.Errorf("setup %q: EncodeText(%q) = %q, want %q", setup, tc.in, got, tc.want)
			}
		}
	}
}

func TestKeyEncoderEncodeTextEdgeCases(t *testing.T) {
	_, enc := newTerminalAndEncoder(t, "")
	if got, err := enc.EncodeText(""); got != nil || err != nil {
		t.Errorf("EncodeText(\"\") = %q, %v; want nil, nil", got, err)
	}
	if got, err := enc.EncodeText("a\xffb"); err == nil {
		t.Errorf("EncodeText(invalid UTF-8) = %q, nil; want an error", got)
	}
}

// The results are owned by the caller: a later encode must not change them.
func TestKeyEncoderResultsAreCopies(t *testing.T) {
	_, enc := newTerminalAndEncoder(t, "")
	first, err := enc.Encode(mustChord(t, "up"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := enc.Encode(mustChord(t, "f12")); err != nil {
		t.Fatal(err)
	}
	if string(first) != "\x1b[A" {
		t.Errorf("earlier result changed to %q", first)
	}
	text, err := enc.EncodeText("abc")
	if err != nil {
		t.Fatal(err)
	}
	text[0] = 'X'
	if again, _ := enc.EncodeText("abc"); string(again) != "abc" {
		t.Errorf("EncodeText result aliases shared state: %q", again)
	}
}

func TestKeyEncoderEncodeTextAllocations(t *testing.T) {
	_, enc := newTerminalAndEncoder(t, "")
	got := testing.AllocsPerRun(100, func() {
		if out, err := enc.EncodeText("hello 世界\n"); err != nil || len(out) == 0 {
			t.Fatalf("EncodeText = %q, %v", out, err)
		}
	})
	if got > 1 {
		t.Errorf("EncodeText: %.0f allocs, want at most 1", got)
	}
}

func TestKeyEncoderClosedTerminal(t *testing.T) {
	tm, enc := newTerminalAndEncoder(t, "")
	if err := tm.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := enc.Encode(mustChord(t, "up")); !errors.Is(err, cvt.ErrClosed) {
		t.Errorf("Encode after terminal Close: err = %v, want ErrClosed", err)
	}
	if _, err := enc.EncodeText("x"); !errors.Is(err, cvt.ErrClosed) {
		t.Errorf("EncodeText after terminal Close: err = %v, want ErrClosed", err)
	}
	if _, err := cvt.NewKeyEncoder(tm); !errors.Is(err, cvt.ErrClosed) {
		t.Errorf("NewKeyEncoder on closed terminal: err = %v, want ErrClosed", err)
	}
}

func TestKeyEncoderClose(t *testing.T) {
	_, enc := newTerminalAndEncoder(t, "")
	enc.Close()
	enc.Close() // idempotent
	if _, err := enc.Encode(mustChord(t, "up")); !errors.Is(err, cvt.ErrEncoderClosed) {
		t.Errorf("Encode after Close: err = %v, want ErrEncoderClosed", err)
	}
	if _, err := enc.EncodeText("x"); !errors.Is(err, cvt.ErrEncoderClosed) {
		t.Errorf("EncodeText after Close: err = %v, want ErrEncoderClosed", err)
	}
}

func TestNewKeyEncoderRejectsForeignTerminal(t *testing.T) {
	if _, err := cvt.NewKeyEncoder(nil); err == nil {
		t.Error("NewKeyEncoder(nil) succeeded")
	}
	if _, err := cvt.NewKeyEncoder(fakeTerminal{}); err == nil {
		t.Error("NewKeyEncoder(fake terminal) succeeded")
	}
}

func TestKeyEncoderRejectsInvalidChord(t *testing.T) {
	_, enc := newTerminalAndEncoder(t, "")
	for name, c := range map[string]keys.Chord{
		"zero chord":    {},
		"unknown key":   {Key: keys.Key(9999)},
		"unknown mod":   {Key: keys.KeyA, Mods: 1 << 7},
		"modifier only": {Mods: keys.ModCtrl},
	} {
		if got, err := enc.Encode(c); err == nil {
			t.Errorf("%s: Encode = %q, nil; want an error", name, got)
		}
	}
}

// fakeTerminal is a vt.Terminal that is not made by cvt.
type fakeTerminal struct{ vt.Terminal }
