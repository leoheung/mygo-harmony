//go:build openharmony

package ohos

import (
	"testing"

	"github.com/egoist/mygo/internal/platform"
)

// The HarmonyOS codes of the keys a git client leans on give the HID usage
// and the Key the content reads, not the raw number.
func TestHarmonyKeyCodes(t *testing.T) {
	for _, c := range []struct {
		code int
		pos  platform.KeyCode
		key  platform.Key
	}{
		{2070, platform.CodeEscape, platform.KeyEscape},
		{2054, platform.CodeEnter, platform.KeyEnter},
		{2055, platform.CodeBackspace, platform.KeyBackspace},
		{2017, platform.CodeKeyA, platform.KeyA},
		{2042, platform.CodeKeyZ, platform.KeyZ},
		{2000, platform.CodeDigit0, platform.Key0},
		{2009, platform.CodeDigit9, platform.Key9},
		{2049, platform.CodeTab, platform.KeyTab},
		{2050, platform.CodeSpace, platform.KeySpace},
		{2047, platform.CodeShiftLeft, platform.KeyUnknown},
		{2072, platform.CodeControlLeft, platform.KeyUnknown},
		{2090, platform.CodeF1, platform.KeyF1},
		{2101, platform.CodeF12, platform.KeyF12},
		{2012, platform.CodeArrowUp, platform.KeyUp},
		{2071, platform.CodeDelete, platform.KeyDelete},
		{2043, platform.CodeComma, platform.KeyComma},
		{2044, platform.CodePeriod, platform.KeyPeriod},
	} {
		if pos := harmonyCode(c.code); pos != c.pos {
			t.Errorf("code %d: pos %d, want %d", c.code, pos, c.pos)
		}
		if key := codePhysical[harmonyCode(c.code)]; key != c.key {
			t.Errorf("code %d: key %d, want %d", c.code, key, c.key)
		}
	}
}

// A press of a letter types it, a Shift press types it upper, and Ctrl
// leaves it to the shortcut; the modifiers held reach every event.
func TestKeyStateTyping(t *testing.T) {
	var k keyState
	// Plain a.
	evs := k.keyEvents(true, 2017)
	if len(evs) != 2 || evs[0].Kind != platform.KeyPressed || evs[0].Key != platform.KeyA ||
		evs[1].Kind != platform.TextInput || evs[1].Text != "a" {
		t.Fatalf("plain a: %+v", evs)
	}
	k.keyEvents(false, 2017)
	// Shift+A types A, with Shift on the key.
	k.keyEvents(true, 2047)
	evs = k.keyEvents(true, 2017)
	var press, text *platform.SurfaceEvent
	for i := range evs {
		switch evs[i].Kind {
		case platform.KeyPressed:
			press = &evs[i]
		case platform.TextInput:
			text = &evs[i]
		}
	}
	if press == nil || press.Mods != platform.ModShift || text == nil || text.Text != "A" {
		t.Fatalf("shift a: %+v", evs)
	}
	k.keyEvents(false, 2017)
	k.keyEvents(false, 2047)
	// Ctrl+A types nothing and carries Ctrl.
	k.keyEvents(true, 2072)
	evs = k.keyEvents(true, 2017)
	for _, ev := range evs {
		if ev.Kind == platform.TextInput {
			t.Fatalf("ctrl a typed: %+v", evs)
		}
		if ev.Kind == platform.KeyPressed && ev.Mods != platform.ModCtrl {
			t.Fatalf("ctrl a mods: %+v", ev)
		}
	}
	k.keyEvents(false, 2017)
	k.keyEvents(false, 2072)
	if k.mods != 0 {
		t.Fatalf("mods after releases: %d", k.mods)
	}
}

// A held key repeats, and the repeat types again; ESC types nothing.
func TestKeyStateRepeat(t *testing.T) {
	var k keyState
	k.keyEvents(true, 2017)
	evs := k.keyEvents(true, 2017)
	var repeat, typed bool
	for _, ev := range evs {
		if ev.Kind == platform.KeyPressed && ev.Repeat {
			repeat = true
		}
		if ev.Kind == platform.TextInput && ev.Text == "a" {
			typed = true
		}
	}
	if !repeat || !typed {
		t.Fatalf("repeat: %+v", evs)
	}
	k.keyEvents(false, 2017)
	evs = k.keyEvents(true, 2070)
	for _, ev := range evs {
		if ev.Kind == platform.TextInput {
			t.Fatalf("escape typed: %+v", evs)
		}
	}
	if evs[0].Key != platform.KeyEscape {
		t.Fatalf("escape key: %+v", evs)
	}
}

// The shift of a digit types its symbol, and Caps Lock flips the letters.
func TestKeyStateShiftCaps(t *testing.T) {
	var k keyState
	k.keyEvents(true, 2047) // shift
	evs := k.keyEvents(true, 2001)
	if evs[len(evs)-1].Text != "!" {
		t.Fatalf("shift 1: %+v", evs)
	}
	k.keyEvents(false, 2001)
	k.keyEvents(false, 2047)
	k.keyEvents(true, 2074) // caps on
	k.keyEvents(false, 2074)
	evs = k.keyEvents(true, 2017)
	if evs[len(evs)-1].Text != "A" {
		t.Fatalf("caps a: %+v", evs)
	}
	k.keyEvents(false, 2017)
	k.keyEvents(true, 2047) // shift+caps cancels
	evs = k.keyEvents(true, 2017)
	if evs[len(evs)-1].Text != "a" {
		t.Fatalf("shift caps a: %+v", evs)
	}
}
