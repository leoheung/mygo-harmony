package platform

import (
	"fmt"
	"sync/atomic"
)

// Diag is where a backend takes the framework's diagnostic lines: the
// system's log, where a phone or a two-in-one shows what its app writes.
// A backend that has one sets it before the app runs; without one the
// lines go to the standard output, which a desktop's terminal shows.
//
// It exists because the standard output is not always the app's to
// redirect: HarmonyOS gives an app no terminal, and taking its file
// descriptors over fails there without a word, so what the framework
// wrote went nowhere and every drag puzzled in the dark.
var diag atomic.Pointer[func(string)]

// SetDiag has the backend take the diagnostic lines. A nil sink gives them
// back to the standard output.
func SetDiag(sink func(string)) {
	if sink == nil {
		diag.Store(nil)
		return
	}
	diag.Store(&sink)
}

// Diagf writes one diagnostic line, formatted as fmt.Printf, to the
// backend's log or to the standard output.
func Diagf(format string, args ...any) {
	if p := diag.Load(); p != nil {
		(*p)(fmt.Sprintf(format, args...))
		return
	}
	fmt.Printf(format, args...)
}