//go:build openharmony

package ohos

import (
	"github.com/egoist/mygo/internal/inotify"
	"github.com/egoist/mygo/internal/platform"
)

// NewFileWatch watches with inotify, which HarmonyOS's Linux kernel has:
// the unsupported stub this overrides made every WatchFiles fail, so an
// app never heard that a terminal or editor changed the tree it shows.
func (*backend) NewFileWatch(notify func(platform.FileWatchNotice)) (platform.FileWatch, error) {
	w, err := inotify.New(notify)
	if err != nil {
		platform.Diagf("mygo: ohos: file watch unavailable: %v", err)
		return nil, err
	}
	platform.Diagf("mygo: ohos: file watch on inotify")
	return w, nil
}