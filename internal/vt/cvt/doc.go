// Package cvt implements vt.Terminal on top of charm.land/cvt, a pure Go
// terminal emulator, so building or testing anything that imports it needs no
// cgo, no C toolchain and no pkg-config. It has two constructors, New and
// NewAnswering, either of which can be passed wherever a vt.Factory is wanted.
//
// # Replies
//
// cvt sends everything the terminal says to the program (replies to queries,
// encoded keys) through an unbuffered io.Pipe, and Write blocks until it is
// read. Every terminal therefore runs a goroutine that drains the pipe until
// Close. New discards what it reads. NewAnswering hands it to the reply
// function in order and, after each Write or Resize, writes a barrier into the
// same pipe and waits for the goroutine to reach it, so all the replies a call
// produced have been delivered when it returns. The reply function runs on the
// drain goroutine rather than the caller's, one call at a time, and never
// after Write or Resize has returned.
//
// The replies are cvt's own: DA1, DA2, DSR 5 (CSI ? 0 n) and DECXCPR values,
// an XTVERSION naming cvt and its version, and colour replies always ended
// with BEL. DA3 is not answered. Default colours and the palette come from the
// default theme and the cell size is 8x16 pixels, so the colour, colour scheme
// (CSI ? 996 n), size (CSI 14, 16 and 18 t) and kitty keyboard flags queries
// are answered too.
//
// # Snapshot
//
// Snapshot is built from the emulator's cells. It reports styled runs in Spans
// as rune-index ranges into the lines. Colours keep their kind: palette
// indexes (SGR 30-37, 90-97, 38;5;n) stay palette entries and 38;2 colours stay
// RGB, so the renderer applies its own theme. Underline of any kind maps to
// Underline; the underline colour, hyperlinks and overline are dropped, and
// scrollback is not part of the snapshot.
//
// Lines are right-trimmed, except for blank cells that render something. A
// blank cell is kept, as one space, when it has a background colour, is
// inverted, underlined or struck through, and every blank up to the last such
// cell is kept with it, so the line keeps the coloured bar a status line,
// swatch or full-screen background draws to the right of its last character.
// A foreground colour, bold, italic, faint or blink alone show nothing on a
// blank, so blanks with only those, and unstyled blanks, are trimmed. Spans
// and Widths are clipped to the kept text.
//
// Widths reports, sparsely and by rune index like Spans, the runes of the
// trimmed lines that do not occupy exactly one cell. A continuation cell of a
// wide character adds no rune; a cell holding a cluster adds one rune per
// codepoint, the first taking the cell's width (an entry only if 2) and the
// rest an entry of 0 cells. Widths is nil when every rune of every line is one
// cell.
//
// cvt always segments text into grapheme clusters, whatever the program does
// with mode 2027, so a program that switches the mode off still gets the
// clustered layout: VS16 widens a narrow base to 2 cells, and a ZWJ sequence, a
// skin tone modifier, a regional indicator pair and a keycap are each one
// 2-cell base followed by zero-width runes.
//
// # Known upstream limitations
//
// Compared to libghostty, charm.land/cvt has the following known differences:
//
//   - Alt-screen and resize quirks: ?1049h and ?1047h home the cursor, ?47h
//     does not switch to the alt screen, and cursor position differs after a
//     narrowing resize.
//   - Split grapheme clusters across Write calls: cvt flushes the pending
//     cluster at the end of every Write, so PTY read boundaries can split ZWJ
//     emoji, combining marks, and flags.
//   - Unicode 17 emoji widths: clipperhouse/displaywidth v0.11.0 uses Unicode
//     17 tables, so e.g. U+1FACC (Unicode 18) is 1 cell wide instead of 2.
//   - Legacy key differences: shift+a -> A, ctrl+i -> \t,
//     ctrl+m/ctrl+enter/shift+enter -> \r, ctrl+f3 -> CSI 1;5R, and DECRST
//     1036 is ignored. In legacy/decckm mode, 24 chords encode to no bytes
//     (record --script fails loudly on them; all encode in kitty and
//     modifyOtherKeys modes).
//   - Minor query reply differences: DA1 advertises Sixel attribute 4 though
//     shellshot does not render Sixel; DA2/DA3, DSR5, DECXCPR, BEL vs ST on
//     OSC replies, mode 2027 always set, ?2048$p -> 0, and XTVERSION reports
//     cvt.
//
// # Concurrency
//
// A Terminal is not safe for concurrent use; callers serialise access, as the
// vt.Terminal contract requires.
package cvt
