package cvt

import (
	"unicode"

	emu "charm.land/cvt"

	"github.com/mikelorant/shellshot/internal/script/keys"
)

// keyEntry is what the cvt encoder needs to know about one key. Printable keys
// have the character they type unshifted in typed, and with Shift (on a US
// keyboard) in shifted; function and navigation keys have neither.
type keyEntry struct {
	code    rune
	typed   rune
	shifted rune
}

func functionKey(code rune) keyEntry { return keyEntry{code: code} }

func printableKey(r, shifted rune) keyEntry {
	return keyEntry{code: r, typed: r, shifted: shifted}
}

// usShifted is what Shift types on the digit keys of a US keyboard.
const usShifted = ")!@#$%^&*("

// keyTable maps every key the script grammar accepts (keys.Names) to its cvt
// key. TestKeyTableCoversEveryScriptKey fails when keys adds a key that is
// missing here.
var keyTable = func() map[keys.Key]keyEntry {
	table := map[keys.Key]keyEntry{
		keys.KeyEnter:     functionKey(emu.KeyEnter),
		keys.KeyTab:       functionKey(emu.KeyTab),
		keys.KeyEsc:       functionKey(emu.KeyEscape),
		keys.KeySpace:     printableKey(' ', ' '),
		keys.KeyBackspace: functionKey(emu.KeyBackspace),
		keys.KeyDelete:    functionKey(emu.KeyDelete),
		keys.KeyInsert:    functionKey(emu.KeyInsert),
		keys.KeyUp:        functionKey(emu.KeyUp),
		keys.KeyDown:      functionKey(emu.KeyDown),
		keys.KeyLeft:      functionKey(emu.KeyLeft),
		keys.KeyRight:     functionKey(emu.KeyRight),
		keys.KeyHome:      functionKey(emu.KeyHome),
		keys.KeyEnd:       functionKey(emu.KeyEnd),
		keys.KeyPageUp:    functionKey(emu.KeyPgUp),
		keys.KeyPageDown:  functionKey(emu.KeyPgDown),

		keys.KeyF1:  functionKey(emu.KeyF1),
		keys.KeyF2:  functionKey(emu.KeyF2),
		keys.KeyF3:  functionKey(emu.KeyF3),
		keys.KeyF4:  functionKey(emu.KeyF4),
		keys.KeyF5:  functionKey(emu.KeyF5),
		keys.KeyF6:  functionKey(emu.KeyF6),
		keys.KeyF7:  functionKey(emu.KeyF7),
		keys.KeyF8:  functionKey(emu.KeyF8),
		keys.KeyF9:  functionKey(emu.KeyF9),
		keys.KeyF10: functionKey(emu.KeyF10),
		keys.KeyF11: functionKey(emu.KeyF11),
		keys.KeyF12: functionKey(emu.KeyF12),
	}
	for i := range 26 {
		r := 'a' + rune(i)
		table[keys.KeyA+keys.Key(i)] = printableKey(r, unicode.ToUpper(r))
	}
	for i := range 10 {
		table[keys.Key0+keys.Key(i)] = printableKey('0'+rune(i), rune(usShifted[i]))
	}
	return table
}()

// modTable maps the script modifiers to cvt's. The keys.Mods bits are listed
// explicitly so a modifier added to keys is caught by
// TestModTableCoversEveryScriptModifier.
var modTable = []struct {
	script keys.Mods
	native emu.KeyMod
}{
	{keys.ModCtrl, emu.ModCtrl},
	{keys.ModAlt, emu.ModAlt},
	{keys.ModShift, emu.ModShift},
}

// nativeMods converts script modifiers to cvt's. ok is false when mods has a
// bit that has no cvt mapping.
func nativeMods(mods keys.Mods) (native emu.KeyMod, ok bool) {
	for _, m := range modTable {
		if mods&m.script != 0 {
			native |= m.native
			mods &^= m.script
		}
	}
	return native, mods == 0
}
