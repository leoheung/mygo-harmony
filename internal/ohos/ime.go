//go:build openharmony

package ohos

/*
#include <stdint.h>
void mygo_host_textinput(char *json);
*/
import "C"

import (
	jsonpkg "encoding/json"
	"unicode/utf16"
	"unicode/utf8"
	"unsafe"

	"github.com/egoist/mygo/internal/platform"
)

// textInputJSON is what the ArkTS host gets when an editable element takes
// or leaves the keyboard. Win is the window the element is in, as the host
// shows the keyboard over that window's page alone.
type textInputJSON struct {
	On     bool    `json:"on"`
	Text   string  `json:"text"`
	Start  int     `json:"start"`
	End    int     `json:"end"`
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Width  float64 `json:"w"`
	Height float64 `json:"h"`
	Win    int     `json:"win"`
}

// setTextInput tells the host that an editable element took the keyboard,
// where its caret is and the text around it, or that it left.
func (s *surface) SetTextInput(t platform.TextInputState) {
	text, start, end := t.Text, t.Start, t.End
	if t.Active && t.Client != nil {
		// A widget with a client of its own (every text input) leaves
		// Text empty: the overlay field needs the document's text and
		// selection to type into, as the platform IMEs read them.
		sel := t.Client.Selection()
		start, end = sel.Range.Start, sel.Range.End
		text, _ = t.Client.TextForRange(platform.TextRange{Start: 0, End: 1 << 30})
	}
	s.imeText = text
	state := textInputJSON{
		On:     t.Active,
		Text:   text,
		Start:  start,
		End:    end,
		X:      t.Caret.X,
		Y:      t.Caret.Y,
		Width:  t.Caret.W,
		Height: t.Caret.H,
		Win:    s.w.id,
	}
	data, err := jsonpkg.Marshal(state)
	if err != nil {
		return
	}
	buf := append(data, 0)
	C.mygo_host_textinput((*C.char)(unsafe.Pointer(&buf[0])))
}

// textInputEvent is what the host sends when the input method composes or
// the user types. Win is the window whose overlay typed it, which the text
// goes to whether or not the user touched that window's content last.
// From and To are UTF-16 offsets in the overlay's text, which the last
// TextInputState said; Replace applies them. Full carries the overlay's
// whole text (an input method's candidate commit), which replaces the
// snapshot the state last gave.
type textInputEvent struct {
	Text      string `json:"text"`
	Composing bool   `json:"composing"`
	From      int    `json:"from"`
	To        int    `json:"to"`
	Win       int    `json:"win"`
	Full      bool   `json:"full"`
}

//export mygo_text_input
func mygo_text_input(jsonPtr *C.char) {
	if jsonPtr == nil {
		return
	}
	var in textInputEvent
	if err := jsonpkg.Unmarshal([]byte(C.GoString(jsonPtr)), &in); err != nil {
		return
	}
	b := current()
	if b == nil {
		return
	}
	b.push(func() {
		var w *window
		if in.Win > 0 {
			b.mu.Lock()
			for _, cand := range b.windows {
				if cand.id == in.Win {
					w = cand
					break
				}
			}
			b.mu.Unlock()
		}
		if w == nil {
			b.mu.Lock()
			if b.inputWin != nil {
				w = b.inputWin
			} else if len(b.windows) > 0 {
				w = b.windows[0]
			}
			b.mu.Unlock()
		}
		if w == nil {
			return
		}
		ev := platform.SurfaceEvent{
			Kind: platform.TextInput,
			Text: in.Text,
		}
		switch {
		case in.Full:
			// The whole overlay text replaces what the state last gave;
			// the snapshot may be empty (a widget with no text of its
			// own), where the replace covers nothing and the text
			// inserts at the caret instead.
			n := len([]rune(w.s.imeText))
			if n > 0 {
				ev.Replace, ev.From, ev.To = true, 0, n
			}
			w.s.imeText = in.Text
		case in.Composing:
			ev.Kind = platform.TextComposition
			ev.Replace, ev.From, ev.To = true, in.From, in.To
		case in.From != 0 || in.To != 0 || in.Text == "":
			// An edit at the overlay's offsets: an insertion away from
			// the start, or a deletion (empty text over a range).
			ev.Replace, ev.From, ev.To = true, in.From, in.To
			w.s.imeText = applyIMEEdit(w.s.imeText, in.From, in.To, in.Text)
		default:
			w.s.imeText += in.Text
		}
		w.deliver(ev)
	})
}

// applyIMEEdit replaces the UTF-16 offsets from..to of s with text, as the
// overlay's own edit did, keeping the mirror the next full replace needs.
func applyIMEEdit(s string, from, to int, text string) string {
	a := utf16RuneOffset(s, from)
	z := utf16RuneOffset(s, to)
	if z < a {
		z = a
	}
	return s[:platform.UTF16ByteOffset(s, a)] + text + s[platform.UTF16ByteOffset(s, z):]
}

// utf16RuneOffset is the rune at a UTF-16 offset of s, clamped to its end.
func utf16RuneOffset(s string, offset int) int {
	if offset <= 0 {
		return 0
	}
	n := 0
	for i := range s {
		if n >= offset {
			return utf8.RuneCountInString(s[:i])
		}
		r, _ := utf8.DecodeRuneInString(s[i:])
		n += utf16.RuneLen(r)
	}
	return utf8.RuneCountInString(s)
}
