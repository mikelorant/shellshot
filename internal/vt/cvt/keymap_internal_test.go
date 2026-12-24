package cvt

import (
	"testing"

	"github.com/mikelorant/shellshot/internal/script/keys"
)

// Every key name the script grammar accepts must have an encoder entry, and
// the table must hold nothing else.
func TestKeyTableCoversEveryScriptKey(t *testing.T) {
	names := keys.Names()
	for _, name := range names {
		c, err := keys.Parse(name)
		if err != nil {
			t.Fatalf("keys.Parse(%q): %v", name, err)
		}
		e, ok := keyTable[c.Key]
		if !ok {
			t.Errorf("key %q has no cvt mapping", name)
			continue
		}
		if e.code == 0 {
			t.Errorf("key %q has no cvt key code", name)
		}
		if printable := e.typed != 0; printable != (e.shifted != 0) {
			t.Errorf("key %q: typed %q and shifted %q must be both set or both zero", name, e.typed, e.shifted)
		}
		if len(name) == 1 && (e.code != rune(name[0]) || e.typed != rune(name[0])) {
			t.Errorf("key %q: code %q, typed %q; want both %q", name, e.code, e.typed, name)
		}
	}
	if len(keyTable) != len(names) {
		t.Errorf("keyTable has %d entries, keys.Names has %d", len(keyTable), len(names))
	}
}

func TestKeyTableMapsDistinctKeys(t *testing.T) {
	seen := map[rune]keys.Key{}
	for k, e := range keyTable {
		if other, dup := seen[e.code]; dup {
			t.Errorf("keys %v and %v map to the same cvt key %d", k, other, e.code)
		}
		seen[e.code] = k
	}
}

func TestKeyTableUSShifted(t *testing.T) {
	for name, want := range map[string]rune{"a": 'A', "z": 'Z', "space": ' ', "1": '!', "2": '@', "5": '%', "8": '*', "9": '(', "0": ')'} {
		c, err := keys.Parse(name)
		if err != nil {
			t.Fatal(err)
		}
		if got := keyTable[c.Key].shifted; got != want {
			t.Errorf("shift+%s types %q, want %q", name, got, want)
		}
	}
}

func TestModTableCoversEveryScriptModifier(t *testing.T) {
	all := keys.ModCtrl | keys.ModAlt | keys.ModShift
	// Each documented modifier maps; the three together cover all bits keys
	// defines (a new keys.Mods bit makes the next check fail).
	for _, m := range []keys.Mods{keys.ModCtrl, keys.ModAlt, keys.ModShift, all} {
		if _, ok := nativeMods(m); !ok {
			t.Errorf("nativeMods(%b) not mapped", m)
		}
	}
	if _, ok := nativeMods(keys.Mods(1 << 3)); ok {
		t.Error("nativeMods accepted a bit keys does not define")
	}
	if len(modTable) != 3 {
		t.Errorf("modTable has %d entries, want 3 (ctrl, alt, shift)", len(modTable))
	}
}
