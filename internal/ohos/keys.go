//go:build openharmony

package ohos

import (
	"github.com/egoist/mygo/internal/platform"
)

// The keyboard of HarmonyOS reports its own key codes (KEYCODE_A is 2017,
// KEYCODE_ESCAPE 2070), which are none of the codes the content reads: the
// key by position is a USB HID usage, and Key names the key the layout
// types. This file translates, tracks the modifiers held and the presses
// not yet released (for auto-repeat), and types the characters a hardware
// keyboard lays out, as the ports of the desktops do.
//
// All of it runs on the backend's main thread: mygo_key pushes its work
// there, so the state needs no lock.

// harmonyCodes maps a HarmonyOS key code to the key by position. The
// letter, digit and punctuation block (2017..2064) is contiguous and in
// QWERTY order, which hidBlock below lays out; the rest is named here.
var harmonyCodes = map[int]platform.KeyCode{
	16: platform.CodeAudioVolumeUp, 17: platform.CodeAudioVolumeDown, 18: platform.CodePower,
	22: platform.CodeAudioVolumeMute,
	2000: platform.CodeDigit0, 2001: platform.CodeDigit1, 2002: platform.CodeDigit2,
	2003: platform.CodeDigit3, 2004: platform.CodeDigit4, 2005: platform.CodeDigit5,
	2006: platform.CodeDigit6, 2007: platform.CodeDigit7, 2008: platform.CodeDigit8,
	2009: platform.CodeDigit9,
	2012: platform.CodeArrowUp, 2013: platform.CodeArrowDown,
	2014: platform.CodeArrowLeft, 2015: platform.CodeArrowRight,
	2016: platform.CodeEnter, // DPAD_CENTER acts as Enter
	2045: platform.CodeAltLeft, 2046: platform.CodeAltRight,
	2047: platform.CodeShiftLeft, 2048: platform.CodeShiftRight,
	2049: platform.CodeTab, 2050: platform.CodeSpace,
	2054: platform.CodeEnter, 2055: platform.CodeBackspace,
	2056: platform.CodeBackquote, 2057: platform.CodeMinus, 2058: platform.CodeEqual,
	2059: platform.CodeBracketLeft, 2060: platform.CodeBracketRight,
	2061: platform.CodeBackslash, 2062: platform.CodeSemicolon,
	2063: platform.CodeQuote, 2064: platform.CodeSlash,
	2067: platform.CodeContextMenu, // MENU
	2068: platform.CodePageUp, 2069: platform.CodePageDown,
	2070: platform.CodeEscape, 2071: platform.CodeDelete,
	2072: platform.CodeControlLeft, 2073: platform.CodeControlRight,
	2074: platform.CodeCapsLock, 2075: platform.CodeScrollLock,
	2076: platform.CodeSuperLeft, 2077: platform.CodeSuperRight,
	2079: platform.CodePrintScreen, // SYSRQ
	2080: platform.CodePause,       // BREAK
	2081: platform.CodeHome, 2082: platform.CodeEnd, 2083: platform.CodeInsert,
	2102: platform.CodeNumLock,
	2103: platform.CodeNumpad0, 2104: platform.CodeNumpad1, 2105: platform.CodeNumpad2,
	2106: platform.CodeNumpad3, 2107: platform.CodeNumpad4, 2108: platform.CodeNumpad5,
	2109: platform.CodeNumpad6, 2110: platform.CodeNumpad7, 2111: platform.CodeNumpad8,
	2112: platform.CodeNumpad9,
	2113: platform.CodeNumpadDivide, 2114: platform.CodeNumpadMultiply,
	2115: platform.CodeNumpadSubtract, 2116: platform.CodeNumpadAdd,
	2117: platform.CodeNumpadDecimal, 2118: platform.CodeNumpadComma,
	2119: platform.CodeNumpadEnter, 2120: platform.CodeNumpadEqual,
	2602: platform.CodeIntlBackslash, 2603: platform.CodeIntlRo,
	2606: platform.CodeConvert, 2608: platform.CodeNonConvert,
	2615: platform.CodeIntlYen,
}

// hidBlock is the HID usage of the letters A..Z (2017..2042) and of COMMA
// and PERIOD (2043, 2044), which follow the letters in HarmonyOS's codes.
func harmonyCode(code int) platform.KeyCode {
	if code >= 2017 && code <= 2042 {
		return platform.CodeKeyA + platform.KeyCode(code-2017)
	}
	switch code {
	case 2043:
		return platform.CodeComma
	case 2044:
		return platform.CodePeriod
	}
	if code >= 2090 && code <= 2101 {
		return platform.CodeF1 + platform.KeyCode(code-2090)
	}
	if code >= 2816 && code <= 2827 {
		return platform.CodeF13 + platform.KeyCode(code-2816)
	}
	return harmonyCodes[code]
}

// codePhysical is the key at a position on an ANSI US keyboard, which
// shortcuts read whatever the layout types. The modifiers and locks have
// no Key of their own.
var codePhysical = map[platform.KeyCode]platform.Key{
	platform.CodeKeyA: platform.KeyA, platform.CodeKeyB: platform.KeyB, platform.CodeKeyC: platform.KeyC,
	platform.CodeKeyD: platform.KeyD, platform.CodeKeyE: platform.KeyE, platform.CodeKeyF: platform.KeyF,
	platform.CodeKeyG: platform.KeyG, platform.CodeKeyH: platform.KeyH, platform.CodeKeyI: platform.KeyI,
	platform.CodeKeyJ: platform.KeyJ, platform.CodeKeyK: platform.KeyK, platform.CodeKeyL: platform.KeyL,
	platform.CodeKeyM: platform.KeyM, platform.CodeKeyN: platform.KeyN, platform.CodeKeyO: platform.KeyO,
	platform.CodeKeyP: platform.KeyP, platform.CodeKeyQ: platform.KeyQ, platform.CodeKeyR: platform.KeyR,
	platform.CodeKeyS: platform.KeyS, platform.CodeKeyT: platform.KeyT, platform.CodeKeyU: platform.KeyU,
	platform.CodeKeyV: platform.KeyV, platform.CodeKeyW: platform.KeyW, platform.CodeKeyX: platform.KeyX,
	platform.CodeKeyY: platform.KeyY, platform.CodeKeyZ: platform.KeyZ,
	platform.CodeDigit1: platform.Key1, platform.CodeDigit2: platform.Key2, platform.CodeDigit3: platform.Key3,
	platform.CodeDigit4: platform.Key4, platform.CodeDigit5: platform.Key5, platform.CodeDigit6: platform.Key6,
	platform.CodeDigit7: platform.Key7, platform.CodeDigit8: platform.Key8, platform.CodeDigit9: platform.Key9,
	platform.CodeDigit0: platform.Key0,
	platform.CodeEnter: platform.KeyEnter, platform.CodeEscape: platform.KeyEscape,
	platform.CodeBackspace: platform.KeyBackspace, platform.CodeTab: platform.KeyTab,
	platform.CodeSpace: platform.KeySpace, platform.CodeMinus: platform.KeyMinus,
	platform.CodeEqual: platform.KeyEqual, platform.CodeBracketLeft: platform.KeyBracketLeft,
	platform.CodeBracketRight: platform.KeyBracketRight, platform.CodeBackslash: platform.KeyBackslash,
	platform.CodeSemicolon: platform.KeySemicolon, platform.CodeQuote: platform.KeyQuote,
	platform.CodeBackquote: platform.KeyBackquote, platform.CodeComma: platform.KeyComma,
	platform.CodePeriod: platform.KeyPeriod, platform.CodeSlash: platform.KeySlash,
	platform.CodeInsert: platform.KeyInsert, platform.CodeHome: platform.KeyHome,
	platform.CodePageUp: platform.KeyPageUp, platform.CodeDelete: platform.KeyDelete,
	platform.CodeEnd: platform.KeyEnd, platform.CodePageDown: platform.KeyPageDown,
	platform.CodeArrowRight: platform.KeyRight, platform.CodeArrowLeft: platform.KeyLeft,
	platform.CodeArrowDown: platform.KeyDown, platform.CodeArrowUp: platform.KeyUp,
	platform.CodeContextMenu: platform.KeyContextMenu,
	platform.CodeNumpadEnter: platform.KeyEnter,
	platform.CodeNumpadDivide: platform.KeySlash,
	platform.CodeNumpadSubtract: platform.KeyMinus,
	platform.CodeNumpadDecimal: platform.KeyPeriod,
	platform.CodeNumpad0: platform.Key0, platform.CodeNumpad1: platform.Key1, platform.CodeNumpad2: platform.Key2,
	platform.CodeNumpad3: platform.Key3, platform.CodeNumpad4: platform.Key4, platform.CodeNumpad5: platform.Key5,
	platform.CodeNumpad6: platform.Key6, platform.CodeNumpad7: platform.Key7, platform.CodeNumpad8: platform.Key8,
	platform.CodeNumpad9: platform.Key9,
}

func init() {
	for i := 0; i < 12; i++ {
		codePhysical[platform.CodeF1+platform.KeyCode(i)] = platform.KeyF1 + platform.Key(i)
	}
}

// modifierOf is the modifier a code holds, 0 for one that is none.
func modifierOf(code platform.KeyCode) platform.Modifiers {
	switch code {
	case platform.CodeShiftLeft, platform.CodeShiftRight:
		return platform.ModShift
	case platform.CodeControlLeft, platform.CodeControlRight:
		return platform.ModCtrl
	case platform.CodeAltLeft, platform.CodeAltRight:
		return platform.ModAlt
	case platform.CodeSuperLeft, platform.CodeSuperRight:
		return platform.ModSuper
	}
	return 0
}

// keyState tracks the modifiers held and the keys pressed but not yet
// released, on the backend's main thread.
type keyState struct {
	mods platform.Modifiers
	caps bool
	held map[platform.KeyCode]bool
}

var keys keyState

// keyEvents translates one HarmonyOS key event into the events the content
// reads: the modifier change, the key itself, and the character a plain
// press types (the layouts of a hardware keyboard, as the desktop ports
// type them; an input method's own text comes as TextInput instead).
func (k *keyState) keyEvents(down bool, code int) []platform.SurfaceEvent {
	pos := harmonyCode(code)
	if pos == platform.CodeUnknown {
		return nil
	}
	if k.held == nil {
		k.held = map[platform.KeyCode]bool{}
	}
	physical := codePhysical[pos]
	var out []platform.SurfaceEvent
	if down {
		repeat := k.held[pos]
		k.held[pos] = true
		if pos == platform.CodeCapsLock {
			k.caps = !k.caps
		}
		if m := modifierOf(pos); m != 0 {
			k.mods |= m
			out = append(out, platform.SurfaceEvent{Kind: platform.ModifiersChanged, Mods: k.mods})
		}
		ev := platform.SurfaceEvent{
			Kind: platform.KeyPressed, Code: pos, PhysicalKey: physical,
			Key: physical, Mods: k.mods, Repeat: repeat,
		}
		// A layout's letter is what the key types; the content's Key
		// follows the layout, which a US one names as the position does.
		out = append(out, ev)
		if r, ok := typedChar(pos, k.mods, k.caps); ok {
			// Repeat types again, as a held key does on every desktop.
			out = append(out, platform.SurfaceEvent{Kind: platform.TextInput, Text: string(r), Mods: k.mods})
		} else if !repeat && pos == platform.CodeNumpadEnter {
			out = append(out, platform.SurfaceEvent{Kind: platform.TextInput, Text: "\n", Mods: k.mods})
		}
		return out
	}
	delete(k.held, pos)
	if m := modifierOf(pos); m != 0 {
		k.mods &^= m
		out = append(out, platform.SurfaceEvent{Kind: platform.ModifiersChanged, Mods: k.mods})
	}
	out = append(out, platform.SurfaceEvent{
		Kind: platform.KeyReleased, Code: pos, PhysicalKey: physical,
		Key: physical, Mods: k.mods,
	})
	return out
}

// reset lets go of everything, as the surface loses the keyboard: the
// releases of keys held go to the window that took it.
func (k *keyState) reset() {
	k.mods = 0
	k.held = nil
}

// typedChar is the character a key types on a US layout with the modifiers
// held, and whether it types one at all: only plain presses and Shift type;
// Ctrl, Alt and Super leave the key to its shortcut. The input method's
// compositions come as TextInput of their own and never pass here.
func typedChar(code platform.KeyCode, mods platform.Modifiers, caps bool) (rune, bool) {
	if mods&^(platform.ModShift) != 0 {
		return 0, false
	}
	shift := mods&platform.ModShift != 0
	upper := shift != caps
	switch {
	case code >= platform.CodeKeyA && code <= platform.CodeKeyZ:
		r := 'a' + rune(code-platform.CodeKeyA)
		if upper {
			r -= 'a' - 'A'
		}
		return r, true
	case code >= platform.CodeDigit1 && code <= platform.CodeDigit9:
		if shift {
			return rune("!@#$%^&*("[code-platform.CodeDigit1]), true
		}
		return '1' + rune(code-platform.CodeDigit1), true
	case code == platform.CodeDigit0:
		if shift {
			return ')', true
		}
		return '0', true
	}
	pairs := map[platform.KeyCode][2]rune{
		platform.CodeSpace:        {' ', ' '},
		platform.CodeMinus:        {'-', '_'},
		platform.CodeEqual:        {'=', '+'},
		platform.CodeBracketLeft:  {'[', '{'},
		platform.CodeBracketRight: {']', '}'},
		platform.CodeBackslash:    {'\\', '|'},
		platform.CodeSemicolon:    {';', ':'},
		platform.CodeQuote:        {'\'', '"'},
		platform.CodeBackquote:    {'`', '~'},
		platform.CodeComma:        {',', '<'},
		platform.CodePeriod:       {'.', '>'},
		platform.CodeSlash:        {'/', '?'},
		platform.CodeNumpadDivide: {'/', '/'},
		platform.CodeNumpadMultiply: {'*', '*'},
		platform.CodeNumpadSubtract: {'-', '-'},
		platform.CodeNumpadAdd:      {'+', '+'},
		platform.CodeNumpadDecimal:  {'.', '.'},
		platform.CodeNumpadEqual:    {'=', '='},
	}
	if p, ok := pairs[code]; ok {
		if shift {
			return p[1], true
		}
		return p[0], true
	}
	if code >= platform.CodeNumpad1 && code <= platform.CodeNumpad9 {
		return '1' + rune(code-platform.CodeNumpad1), true
	}
	if code == platform.CodeNumpad0 {
		return '0', true
	}
	return 0, false
}
