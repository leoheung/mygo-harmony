//go:build openharmony

// Package ohos is MyGo's OpenHarmony (HarmonyOS) backend: a HarmonyOS app's
// native module makes an XComponent, hands its OHNativeWindow to Go through
// the C API in api.go, and this package runs MyGo's loop on that window,
// drawing native UI with OpenGL ES over EGL.
//
// What is not here yet (inert, through internal/unsupported): web pages,
// menus, dialogs, clipboard, notifications, IME and accessibility.
package ohos

import (
	"errors"
	"log"
	"sync"
	"time"

	"golang.org/x/sys/unix"

	"github.com/egoist/mygo/internal/platform"
	"github.com/egoist/mygo/internal/unsupported"
)

// backend runs one application.
type backend struct {
	*unsupported.Backend

	mu       sync.Mutex
	cond     *sync.Cond
	wake     chan struct{}
	queue    []func()
	windows  []*window
	inputWin *window // the window the user touched last, as the input events of the host carry no window of their own
	quit     bool
	tid      int

	// What the input arbitrator keeps (arbitrateTouch): the windows a
	// mouse button presses, and the touch of a window that may be the
	// mouse the system mirrors, waiting to learn whose it is. The move
	// of a pressed touch waits too, for the mouse's own move pairs with
	// its mirror's and the touch of a finger goes alone: the synthetic
	// mouse of a finger presses but never moves. While the finger's own
	// touch is out, the window's mouse stays back (suppress).
	mouseHeld map[int]int
	pendDown  map[int]*touchDown
	heldMove  map[int]*touchHold
	suppress  map[int]time.Time

	h    platform.AppHandler
	opts platform.AppOptions
}

// New returns the OpenHarmony backend.
func New() platform.Backend {
	b := &backend{
		Backend: unsupported.New(),
		wake:    make(chan struct{}, 1),
		tid:     unix.Gettid(),
	}
	b.cond = sync.NewCond(&b.mu)
	setActive(b)
	return b
}

func (*backend) Name() string { return "openharmony/xcomponent" }

func (b *backend) Init(h platform.AppHandler, opts platform.AppOptions) error {
	b.mu.Lock()
	b.h = h
	b.opts = opts
	b.mu.Unlock()
	return nil
}

func (b *backend) IsMainThread() bool {
	b.mu.Lock()
	tid := b.tid
	b.mu.Unlock()
	return tid != 0 && unix.Gettid() == tid
}

func (b *backend) Signal() {
	b.mu.Lock()
	b.queue = append(b.queue, func() { b.h.Dispatch() })
	b.mu.Unlock()
	b.Wake()
}

func (b *backend) Step() {
	select {
	case <-b.wake:
	case <-time.After(10 * time.Millisecond):
	}
}

func (b *backend) Wake() {
	select {
	case b.wake <- struct{}{}:
	default:
	}
	b.mu.Lock()
	b.cond.Broadcast()
	b.mu.Unlock()
}

func (b *backend) Quit() {
	b.mu.Lock()
	b.quit = true
	b.mu.Unlock()
	b.Wake()
}

// exitHost tells the host the app ended: its loop and windows are gone, so
// the ability ends too, as nothing of the app's is left on the screen.
func (b *backend) exitHost() {
	if _, err := callHost("app.exit", map[string]any{}); err != nil {
		log.Printf("ohos: app.exit failed: %v", err)
	}
}

// allClosed quits the app once its last window did: the host ends the
// ability with it.
func (b *backend) allClosed() {
	b.mu.Lock()
	windows := len(b.windows)
	open := false
	for _, w := range b.windows {
		if !w.closed {
			open = true
			break
		}
	}
	b.mu.Unlock()
	if windows > 0 && !open {
		b.Quit()
	}
}

// Run runs the event loop on the calling (main) thread.
func (b *backend) Run() error {
	b.mu.Lock()
	b.tid = unix.Gettid()
	b.mu.Unlock()

	b.h.Ready()

	tick := time.NewTicker(frameInterval())
	defer tick.Stop()
	for {
		b.mu.Lock()
		if b.quit {
			b.mu.Unlock()
			b.exitHost()
			return nil
		}
		queue := b.queue
		b.queue = nil
		var frames []*window
		for _, w := range b.windows {
			if w.s.frameWanted && !w.s.gone && w.visible && !w.s.occluded {
				w.s.frameWanted = false
				frames = append(frames, w)
			}
		}
		b.mu.Unlock()

		for _, f := range queue {
			f()
		}
		for _, w := range frames {
			w.deliverFrame()
		}
		select {
		case <-b.wake:
		case <-tick.C:
		}
	}
}

// push schedules f to run on the main thread.
func (b *backend) push(f func()) {
	b.mu.Lock()
	if b.h != nil {
		b.queue = append(b.queue, f)
	}
	b.mu.Unlock()
	b.Wake()
}

func (b *backend) NewWindow(opts *platform.WindowOptions, h platform.WindowHandler) (platform.Window, error) {
	w := &window{
		b:         b,
		h:         h,
		title:     opts.Title,
		visible:   true,
		focused:   true,
		bounds:    platform.Rect{X: opts.X, Y: opts.Y, Width: opts.Width, Height: opts.Height},
		resizable: true,
	}
	w.s = &surface{w: w, refresh: float64(time.Second) / float64(frameInterval())}

	// A window with a page shows it instead of drawing a surface: the host
	// puts an ArkUI Web component where the XComponent of the others is.
	webWindow := !opts.Surface

	kind, formName := readDevice()
	log.Printf("ohos: form %s", formName)

	var native uintptr
	var width, height, scale float64
	var ok bool
	b.mu.Lock()
	first := len(b.windows) == 0 || kind == formPhone
	id := len(b.windows)
	w.id = id
	b.mu.Unlock()
	switch {
	case webWindow:
		log.Printf("ohos: asking host for the window %d's page", id)
		if _, err := callHost("web.create", map[string]any{"id": id, "title": opts.Title}); err != nil {
			log.Printf("ohos: web.create failed: %v", err)
		}
		w.web = newWeb(w)
		// A page has no surface: the loop draws nothing into it.
		w.s.gone = true
	case first:
		native, width, height, scale, ok = takeNativeSurface(5 * time.Second)
	default:
		log.Printf("ohos: asking host for window %d", id)
		// The name and the size ride along, so the host makes the window
		// as the desktop ones are: titled, and as big as the app asked.
		if _, err := callHost("window.create", map[string]any{
			"id": id, "title": opts.Title, "w": opts.Width, "h": opts.Height,
		}); err != nil {
			log.Printf("ohos: window.create failed: %v", err)
		}
		native, width, height, scale, ok = takeSurfaceByID(uintptr(id), 10*time.Second)
		log.Printf("ohos: window %d surface=%#x ok=%v", id, native, ok)
	}
	if !ok && !webWindow {
		return nil, errors.New("ohos: no native surface from the host (is the XComponent mounted?)")
	}
	if !webWindow {
		w.s.setNative(native, width, height, scale)
	}

	b.mu.Lock()
	b.windows = append(b.windows, w)
	if first && len(b.windows) > 1 {
		for _, older := range b.windows[:len(b.windows)-1] {
			older.visible = false
			older.s.frameWanted = false
		}
	}
	b.mu.Unlock()
	b.Wake()

	if webWindow {
		// The page's URL comes as LoadURL or LoadHTML, once the window is
		// made: the commands wait for the host's Web component to be there.
		w.web.waitForReady(10 * time.Second)
		if opts.BackgroundColor != nil {
			w.SetBackgroundColor(*opts.BackgroundColor)
		}
		b.Wake()
		return w, nil
	}
	w.h.Resized()
	w.s.frameWanted = true
	w.s.SetTextInput(platform.TextInputState{Active: false})
	b.Wake()
	return w, nil
}
