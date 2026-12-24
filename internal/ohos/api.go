//go:build openharmony

package ohos

/*
#include <stdint.h>
#include <stdlib.h>
*/
import "C"

import (
	"math"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"
	"unsafe"

	"github.com/egoist/mygo/internal/platform"
)

// active is the running backend, if any: the host's callbacks find it
// here, since C cannot call Go methods.
var (
	activeMu sync.Mutex
	active   *backend
)

// surfaceMu guards the native surface the host reports; ArkTS may mount the
// XComponent before or after the app starts.
var (
	surfaceMu     sync.Mutex
	surfaceNative uintptr
	surfaceW      float64
	surfaceH      float64
	surfaceScale  float64
	surfaceSet    bool
	surfaceByID   map[uintptr]nativeSurface
	surfaceCh     = make(chan struct{}, 1)
)

func setActive(b *backend) {
	activeMu.Lock()
	active = b
	activeMu.Unlock()
}

func current() *backend {
	activeMu.Lock()
	defer activeMu.Unlock()
	return active
}

func notifySurface() {
	select {
	case surfaceCh <- struct{}{}:
	default:
	}
}

// takeNativeSurface waits until the host reported a native window.
func takeNativeSurface(timeout time.Duration) (uintptr, float64, float64, float64, bool) {
	deadline := time.Now().Add(timeout)
	for {
		surfaceMu.Lock()
		if surfaceSet && surfaceNative != 0 {
			n, w, h, s := surfaceNative, surfaceW, surfaceH, surfaceScale
			surfaceMu.Unlock()
			return n, w, h, s, true
		}
		surfaceMu.Unlock()
		if time.Now().After(deadline) {
			return 0, 0, 0, 0, false
		}
		select {
		case <-surfaceCh:
		case <-time.After(20 * time.Millisecond):
		}
	}
}

//go:linkname mainMain main.main
func mainMain()

//export mygo_start
func mygo_start(filesDir *C.char) {
	dir := ""
	if filesDir != nil {
		dir = C.GoString(filesDir)
	}
	takeDiag()
	redirectOutput()
	// HarmonyOS gives the app no HOME or XDG_CONFIG_HOME, and ohos-go's
	// runtime.GOOS is "linux", so os.UserConfigDir has nothing to resolve:
	// everything saved between launches (recent documents, settings) is lost
	// on restart. The host's filesDir is the app's persistent private
	// directory; use it as HOME and keep config under .config.
	if dir != "" {
		_ = os.Setenv("HOME", dir)
		_ = os.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, ".config"))
	}
	if cfg, err := os.UserConfigDir(); err != nil {
		platform.Diagf("mygo: ohos: UserConfigDir failed: %v (filesDir=%q)", err, dir)
	} else {
		platform.Diagf("mygo: ohos: HOME=%q config=%q", dir, cfg)
	}
	// A HarmonyOS app has no command-line arguments, but ohos-go's musl
	// runtime fills os.Args from /proc/self/cmdline, which can carry a
	// spurious argument ("/"). Apps that treat os.Args[1] as a file to open
	// then report a bogus error on startup. Keep only the program name.
	if len(os.Args) > 1 {
		platform.Diagf("mygo: ohos: ignoring startup args=%q", os.Args[1:])
		os.Args = os.Args[:1]
	}
	go func() {
		runtime.LockOSThread()
		mainMain()
	}()
}

//export mygo_surface_created
func mygo_surface_created(native C.uintptr_t, width, height, scale C.double) {
	surfaceMu.Lock()
	surfaceNative = uintptr(native)
	surfaceW = float64(width)
	surfaceH = float64(height)
	surfaceScale = float64(scale)
	surfaceSet = true
	surfaceMu.Unlock()
	notifySurface()

	if b := current(); b != nil {
		b.push(func() { b.resizeSurface(uintptr(native), float64(width), float64(height), float64(scale)) })
	}
}

//export mygo_surface_resized
func mygo_surface_resized(width, height, scale C.double) {
	surfaceMu.Lock()
	surfaceW = float64(width)
	surfaceH = float64(height)
	surfaceScale = float64(scale)
	surfaceMu.Unlock()

	if b := current(); b != nil {
		b.push(func() { b.resizeSurface(0, float64(width), float64(height), float64(scale)) })
	}
}

//export mygo_surface_destroyed
func mygo_surface_destroyed() {
	// Keep windows bound: the framework recreates surfaces as components
	// mount, and a window that lost its surface only skips frames.
}

// mygo_touch delivers a finger's event as it came. The gesture is the
// framework's to judge (ui's touch pipeline): it knows what the finger
// landed on, and takes a drag of a divider, a pan of a list or a tap
// apart, with the slop, the reach and the fling of a touch screen.
//
// This used to judge the gesture here too, turning a drag past six DIPs
// into a scroll and ending the press with it. That was written while the
// framework took no touches at all, and once it did, the two judges
// fought: this one's slop came first, so it ended the press the
// framework's drag had just begun, and the divider jumped to its limit
// where the finger let go. One judge, and the one that knows the view.
//
//export mygo_touch
func mygo_touch(phase C.int, id C.int, x, y, pressure C.double) {
	b := current()
	if b == nil {
		return
	}
	var kind platform.SurfaceEventKind
	switch int(phase) {
	case 0:
		kind = platform.PointerDown
	case 1:
		kind = platform.PointerMove
	case 2:
		kind = platform.PointerUp
	default:
		kind = platform.PointerCancel
	}
	ev := platform.SurfaceEvent{
		Kind:     kind,
		X:        float64(x),
		Y:        float64(y),
		Pointer:  platform.PointerTouch,
		Touch:    true,
		Pressure: float64(pressure),
		ID:       uint64(id),
	}
	b.push(func() { b.deliver(ev) })
}

// The wheel: a notch of it is a push that glides to a stop, as scrolling
// does in macOS. Each notch adds to the speed, and a frame moves by the
// speed, which falls to 1/e every wheelTau: the notches of a spin add up,
// and the content settles a moment after the wheel rests.
var (
	wheelMu      sync.Mutex
	wheelVX      float64
	wheelVY      float64
	wheelX       float64
	wheelY       float64
	wheelGliding bool
)

const (
	wheelTau   = 130.0 // milliseconds
	wheelStop  = 0.05  // DIPs per millisecond
	wheelFrame = 8
)

//export mygo_scroll_at
func mygo_scroll_at(dx, dy, x, y C.double) {
	b := current()
	if b == nil {
		return
	}
	// A part of the notch goes at once, as the wheel expects, and the rest
	// glides: what covers the rest is the speed it falls from.
	const now = 0.35
	wheelMu.Lock()
	wheelX, wheelY = float64(x), float64(y)
	wheelVX += float64(dx) * (1 - now) / wheelTau
	wheelVY += float64(dy) * (1 - now) / wheelTau
	start := !wheelGliding
	wheelGliding = true
	wheelMu.Unlock()
	b.push(func() {
		b.deliver(platform.SurfaceEvent{Kind: platform.PointerScroll, X: float64(x), Y: float64(y),
			DX: float64(dx) * now, DY: float64(dy) * now, Precise: true})
	})
	if start {
		go glideWheel(b)
	}
}

// glideWheel moves the content the wheel pushed, slower and slower.
func glideWheel(b *backend) {
	last := time.Now()
	for {
		time.Sleep(wheelFrame * time.Millisecond)
		now := time.Now()
		dt := now.Sub(last).Seconds() * 1000
		last = now
		if dt <= 0 {
			continue
		}
		wheelMu.Lock()
		decay := math.Exp(-dt / wheelTau)
		wheelVX *= decay
		wheelVY *= decay
		dx, dy := wheelVX*dt, wheelVY*dt
		x, y := wheelX, wheelY
		rest := math.Hypot(wheelVX, wheelVY) < wheelStop
		if rest {
			wheelGliding = false
			wheelVX, wheelVY = 0, 0
		}
		wheelMu.Unlock()
		if rest {
			return
		}
		b.push(func() {
			b.deliver(platform.SurfaceEvent{Kind: platform.PointerScroll, X: x, Y: y,
				DX: dx, DY: dy, Precise: true})
		})
	}
}

//export mygo_scroll
func mygo_scroll(dx, dy C.double) {
	b := current()
	if b == nil {
		return
	}
	ev := platform.SurfaceEvent{Kind: platform.PointerScroll, DX: float64(dx), DY: float64(dy), Precise: true}
	b.push(func() { b.deliver(ev) })
}

//export mygo_quit
func mygo_quit() {
	if b := current(); b != nil {
		b.Quit()
	}
}

// resizeSurface applies a new native window and size to the windows that
// draw into it. The host reports the first window's surface without an id:
// only the windows drawing into that surface take the size, as the windows
// of their own keep their own, which a resize of the first one's must not
// overwrite.
func (b *backend) resizeSurface(native uintptr, widthPx, heightPx, scale float64) {
	if native == 0 {
		surfaceMu.Lock()
		native = surfaceNative
		surfaceMu.Unlock()
	}
	if native == 0 {
		return
	}
	b.mu.Lock()
	ws := append([]*window(nil), b.windows...)
	b.mu.Unlock()
	for _, w := range ws {
		if w.s.native != native {
			continue
		}
		renew := w.s.widthPx != widthPx || w.s.heightPx != heightPx
		w.s.setNative(native, widthPx, heightPx, scale)
		w.s.gone = false
		w.s.frameWanted = true
		if renew {
			// The EGL surface draws into the window's buffers: a new size
			// needs one made on them again.
			w.deliver(platform.SurfaceEvent{Kind: platform.SurfaceRenew})
		}
		w.h.Resized()
	}
	b.Wake()
}

// deliver hands an input event to the window the user touched last, or,
// before any touch, to the first one: the host's input callbacks tell
// which XComponent they came from, and takeInput notes it here.
func (b *backend) deliver(ev platform.SurfaceEvent) {
	b.mu.Lock()
	var w *window
	if b.inputWin != nil {
		w = b.inputWin
	} else if len(b.windows) > 0 {
		w = b.windows[0]
	}
	b.mu.Unlock()
	if w != nil {
		w.deliver(ev)
	}
}

// takeInput notes that the input of the window id heads for this backend.
func (b *backend) takeInput(id int) {
	b.mu.Lock()
	for _, cand := range b.windows {
		if cand.id == id {
			b.inputWin = cand
			break
		}
	}
	b.mu.Unlock()
}

// mygo_touch_id delivers a touch of the window id: the rest is as
// mygo_touch, which answers the first window alone.
//
//export mygo_touch_id
func mygo_touch_id(win C.ulonglong, phase C.int, id C.int, x, y, pressure C.double) {
	if b := current(); b != nil {
		b.takeInput(int(win))
	}
	mygo_touch(phase, id, x, y, pressure)
}

// mygo_mouse_id delivers a mouse event of the window id.
//
//export mygo_mouse_id
func mygo_mouse_id(win C.ulonglong, phase C.int, x, y C.double, button C.int) {
	if b := current(); b != nil {
		b.takeInput(int(win))
	}
	mygo_mouse(phase, x, y, button)
}

// mygo_key_id delivers a key event of the window id.
//
//export mygo_key_id
func mygo_key_id(win C.ulonglong, down C.int, code C.int, text *C.char) {
	if b := current(); b != nil {
		b.takeInput(int(win))
	}
	mygo_key(down, code, text)
}

// mygo_scroll_id delivers a wheel event of the window id.
//
//export mygo_scroll_id
func mygo_scroll_id(win C.ulonglong, dx, dy, x, y C.double) {
	if b := current(); b != nil {
		b.takeInput(int(win))
	}
	mygo_scroll_at(dx, dy, x, y)
}

// mygo_frame is called by the host's XComponent frame callback on every
// display refresh: the loop then delivers the frame the content asked for.
//
//export mygo_frame
func mygo_frame() {
	if b := current(); b != nil {
		b.Wake()
	}
}

// mygo_surface_shown_id tells whether the XComponent of the window id is
// on screen: a hidden one is not drawn. The windows hide one at a time, as
// their own windows do, and the app is active while any of them is.
//
//export mygo_surface_shown_id
func mygo_surface_shown_id(id C.ulonglong, shown C.int) {
	b := current()
	if b == nil {
		return
	}
	b.push(func() {
		b.mu.Lock()
		var w *window
		was := false
		for _, cand := range b.windows {
			if !cand.s.occluded {
				was = true
			}
			if cand.id == int(id) {
				w = cand
			}
		}
		if w == nil {
			b.mu.Unlock()
			return
		}
		w.s.occluded = shown == 0
		if shown != 0 {
			w.s.frameWanted = true
		}
		now := false
		for _, cand := range b.windows {
			if !cand.s.occluded {
				now = true
			}
		}
		resigned, became := was && !now, !was && now
		b.mu.Unlock()
		if resigned {
			b.h.DidResignActive()
		}
		if became {
			b.h.DidBecomeActive()
		}
		b.Wake()
	})
}

// mygo_surface_shown tells whether the XComponent is on screen: a hidden
// one is not drawn, as the app is in the background.
//
//export mygo_surface_shown
func mygo_surface_shown(shown C.int) {
	b := current()
	if b == nil {
		return
	}
	b.mu.Lock()
	ws := append([]*window(nil), b.windows...)
	b.mu.Unlock()
	for _, w := range ws {
		w.s.occluded = shown == 0
		if shown == 0 {
			b.h.DidResignActive()
		} else {
			b.h.DidBecomeActive()
		}
		if shown != 0 {
			w.s.frameWanted = true
		}
	}
	b.Wake()
}

// mygo_mouse delivers a mouse event, in DIPs: phase 0 press, 1 move,
// 2 release, 3 cancel.
//
//export mygo_mouse
func mygo_mouse(phase C.int, x, y C.double, button C.int) {
	b := current()
	if b == nil {
		return
	}
	var kind platform.SurfaceEventKind
	switch int(phase) {
	case 0:
		kind = platform.PointerDown
	case 2:
		kind = platform.PointerUp
	case 3:
		kind = platform.PointerCancel
	default:
		kind = platform.PointerMove
	}
	ev := platform.SurfaceEvent{
		Kind:    kind,
		X:       float64(x),
		Y:       float64(y),
		Button:  int(button),
		Pointer: platform.PointerMouse,
	}
	b.push(func() { b.deliver(ev) })
}

// mygo_key delivers a key event by its HarmonyOS key code, which keys.go
// translates to the codes and keys the content reads, with the modifiers
// held and the characters typed. The translation runs on the main thread,
// where its state lives.
//
//export mygo_key
func mygo_key(down C.int, code C.int, text *C.char) {
	b := current()
	if b == nil {
		return
	}
	pressed, hc := down != 0, int(code)
	var typed string
	if text != nil {
		typed = C.GoString(text)
	}
	b.push(func() {
		for _, ev := range keys.keyEvents(pressed, hc) {
			b.deliver(ev)
		}
		if typed != "" {
			b.deliver(platform.SurfaceEvent{Kind: platform.TextInput, Text: typed})
		}
	})
}

// mygo_focus_id reports the XComponent of the window id gaining (1) or
// losing (0) the keyboard's focus: the content lets go of the keys held
// when it loses it, as their releases go to the window that took it.
//
//export mygo_focus_id
func mygo_focus_id(win C.ulonglong, focused C.int) {
	b := current()
	if b == nil {
		return
	}
	id, on := int(win), focused != 0
	b.push(func() {
		b.takeInput(id)
		if on {
			b.deliver(platform.SurfaceEvent{Kind: platform.SurfaceFocus})
		} else {
			// The focus went to the ime overlay of the same window, or
			// to another window whose own focus event follows: the edit
			// session stays. Only the modifiers let go, as their
			// releases land on whoever took the focus.
			keys.reset()
		}
	})
}

// mygo_surface_created_id is mygo_surface_created for a window identified by
// its XComponent: a host with several XComponents makes one window each.
// The surface of a window that the content has not made yet waits for it in
// surfaceByID, which NewWindow takes (takeSurfaceByID).
//
//export mygo_surface_created_id
func mygo_surface_created_id(id C.ulonglong, native C.uintptr_t, width, height, scale C.double) {
	surfaceMu.Lock()
	if surfaceByID == nil {
		surfaceByID = map[uintptr]nativeSurface{}
	}
	surfaceByID[uintptr(id)] = nativeSurface{
		native: uintptr(native),
		width:  float64(width),
		height: float64(height),
		scale:  float64(scale),
	}
	if uintptr(id) == 0 {
		// The first window's surface: the ones waiting for a native window
		// take it here, as hosts of a single XComponent report it without
		// an id.
		surfaceNative = uintptr(native)
		surfaceW = float64(width)
		surfaceH = float64(height)
		surfaceScale = float64(scale)
		surfaceSet = true
	}
	surfaceMu.Unlock()
	notifySurface()

	b := current()
	if b == nil {
		return
	}
	b.push(func() {
		b.mu.Lock()
		var w *window
		for _, cand := range b.windows {
			if cand.id == int(id) {
				w = cand
				break
			}
		}
		b.mu.Unlock()
		if w == nil {
			return // NewWindow takes it when it comes
		}
		renew := w.s.native != uintptr(native) || w.s.widthPx != float64(width) || w.s.heightPx != float64(height)
		w.s.setNative(uintptr(native), float64(width), float64(height), float64(scale))
		w.s.gone = false
		w.s.frameWanted = true
		if renew {
			w.deliver(platform.SurfaceEvent{Kind: platform.SurfaceRenew})
		}
		w.h.Resized()
	})
	b.Wake()
}

// mygo_surface_resized_id resizes the window of one XComponent only: a host
// with several XComponents resizes them as they mount and move.
//
// mygo_resize_id resizes the window of one XComponent: the host tells the
// size its component has, in its own units, of the window of that id.
//
//export mygo_resize_id
func mygo_resize_id(id C.int, width, height, scale C.double) {
	b := current()
	if b == nil {
		return
	}
	b.push(func() {
		b.mu.Lock()
		var w *window
		for _, cand := range b.windows {
			if cand.id == int(id) {
				w = cand
				break
			}
		}
		b.mu.Unlock()
		if w == nil || w.s.scale <= 0 {
			return
		}
		s := float64(scale)
		if s <= 0 {
			s = w.s.scale
		}
		widthPx, heightPx := float64(width)*s, float64(height)*s
		renew := w.s.widthPx != widthPx || w.s.heightPx != heightPx
		w.s.setNative(w.s.native, widthPx, heightPx, s)
		w.s.gone = false
		w.s.frameWanted = true
		if renew {
			w.deliver(platform.SurfaceEvent{Kind: platform.SurfaceRenew})
		}
		w.h.Resized()
	})
	b.Wake()
}

//export mygo_surface_resized_id
func mygo_surface_resized_id(id C.ulonglong, width, height, scale C.double) {
	b := current()
	if b == nil {
		return
	}
	b.push(func() {
		b.mu.Lock()
		var w *window
		for _, cand := range b.windows {
			if cand.id == int(id) {
				w = cand
				break
			}
		}
		b.mu.Unlock()
		if w == nil {
			return
		}
		renew := w.s.widthPx != float64(width) || w.s.heightPx != float64(height)
		w.s.setNative(w.s.native, float64(width), float64(height), float64(scale))
		w.s.gone = false
		w.s.frameWanted = true
		if renew {
			w.deliver(platform.SurfaceEvent{Kind: platform.SurfaceRenew})
		}
		w.h.Resized()
	})
}

// mygo_window_closed is called when the host destroyed a window's own
// window: the user pressed its close button.
//
//export mygo_window_closed
func mygo_window_closed(id C.int) {
	b := current()
	if b == nil {
		return
	}
	b.push(func() {
		b.mu.Lock()
		var w *window
		for _, cand := range b.windows {
			if cand.id == int(id) {
				w = cand
				break
			}
		}
		b.mu.Unlock()
		if w == nil || w.closed {
			return
		}
		w.closed = true
		w.visible = false
		w.s.gone = true
		w.h.Closed()
		w.b.allClosed()
	})
}

// nativeSurface is a surface the host made, waiting for the window it
// belongs to.
type nativeSurface struct {
	native        uintptr
	width, height float64
	scale         float64
}

// takeSurfaceByID waits for the surface of the window with the given id,
// which the host makes as it mounts that window's XComponent.
func takeSurfaceByID(id uintptr, timeout time.Duration) (native uintptr, width, height, scale float64, ok bool) {
	deadline := time.Now().Add(timeout)
	for {
		surfaceMu.Lock()
		ns, have := surfaceByID[id]
		surfaceMu.Unlock()
		if have && ns.native != 0 {
			return ns.native, ns.width, ns.height, ns.scale, true
		}
		if !time.Now().Before(deadline) {
			return 0, 0, 0, 0, false
		}
		time.Sleep(5 * time.Millisecond)
	}
}

//export mygo_web_ready
func mygo_web_ready(id C.int) {
	b := current()
	if b == nil {
		return
	}
	b.push(func() {
		if w := b.webWindowOf(int(id)); w != nil && w.web != nil {
			w.web.markReady()
		}
	})
}

//export mygo_web_nav
func mygo_web_nav(id, kind C.int, text *C.char, code C.int) {
	b := current()
	if b == nil {
		return
	}
	s := ""
	if text != nil {
		s = C.GoString(text)
	}
	b.push(func() { b.webNav(int(id), int(kind), s, int(code)) })
}

//export mygo_web_history
func mygo_web_history(id C.int, canBack, canFwd C.int) {
	b := current()
	if b == nil {
		return
	}
	b.push(func() { b.webHistory(int(id), canBack != 0, canFwd != 0) })
}

//export mygo_web_message
func mygo_web_message(id C.int, msg *C.char) {
	b := current()
	if b == nil || msg == nil {
		return
	}
	s := C.GoString(msg)
	b.push(func() { b.webMessage(int(id), s) })
}

//export mygo_web_async_result
func mygo_web_async_result(id C.int, result *C.char) {
	b := current()
	if b == nil || result == nil {
		return
	}
	s := C.GoString(result)
	b.push(func() { b.webAsyncResult(int(id), s) })
}

// mygo_web_scheme serves a request the host intercepted and returns what
// protocol.go answered, as JSON: the host's interceptor answers at once, so
// this waits for the main thread, and the host frees the string.
//
//export mygo_web_scheme
func mygo_web_scheme(id C.int, url, method, header, body *C.char) *C.char {
	b := current()
	if b == nil {
		return C.CString("")
	}
	arg := func(p *C.char) string {
		if p == nil {
			return ""
		}
		return C.GoString(p)
	}
	u, m, h, bd := arg(url), arg(method), arg(header), arg(body)
	out := b.webScheme(int(id), 0, u, m, h, bd)
	return C.CString(out)
}

//export mygo_web_close_request
func mygo_web_close_request(id C.int) {
	b := current()
	if b == nil {
		return
	}
	b.push(func() { b.webCloseRequest(int(id)) })
}

// mygo_free frees a string this side made for the host, as a served request
// of a scheme the host intercepted.
//
//export mygo_free
func mygo_free(p *C.char) {
	if p != nil {
		C.free(unsafe.Pointer(p))
	}
}
