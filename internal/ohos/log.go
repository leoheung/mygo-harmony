//go:build openharmony

package ohos

/*
#include <stdint.h>
#include <stdlib.h>
void mygo_log(int level, char *line, int len);
*/
import "C"

import (
	"bufio"
	"os"
	"syscall"
	"unsafe"

	"github.com/egoist/mygo/internal/platform"
)

// logLine sends one line to the system's log. It copies the line into C
// memory and terminates it: the host prints it as a C string, and a Go
// string's bytes end where the next one begins.
func logLine(level int, line string) {
	if line == "" {
		return
	}
	p := C.CString(line)
	defer C.free(unsafe.Pointer(p))
	C.mygo_log(C.int(level), p, C.int(len(line)))
}

// takeDiag has the framework's diagnostics come to the system's log
// directly, without the standard output between them: HarmonyOS gives an
// app no terminal, and redirectOutput's file descriptors do not always
// take, which left every diagnostic written to nothing.
func takeDiag() {
	platform.SetDiag(func(line string) { logLine(0, line) })
	logLine(0, "mygo: diagnostics reach the system log")
}

// redirectOutput sends what the app writes to its standard output and error
// to the system's log, where HarmonyOS shows nothing of them. What fails
// says so: a silent failure here is a debugging session in the dark.
func redirectOutput() {
	for _, fd := range []int{1, 2} {
		level := 0
		if fd == 2 {
			level = 1
		}
		r, w, err := os.Pipe()
		if err != nil {
			logLine(1, "mygo: no pipe for fd "+itoa(fd)+": "+err.Error())
			continue
		}
		if err := syscall.Dup3(int(w.Fd()), fd, 0); err != nil {
			logLine(1, "mygo: fd "+itoa(fd)+" not taken: "+err.Error())
			r.Close()
			w.Close()
			continue
		}
		w.Close()
		go func(r *os.File, level int) {
			s := bufio.NewScanner(r)
			s.Buffer(make([]byte, 4096), 1<<20)
			for s.Scan() {
				logLine(level, s.Text())
			}
		}(r, level)
	}
}
