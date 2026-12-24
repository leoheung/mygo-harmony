//go:build openharmony

package ohos

import (
	"github.com/egoist/mygo/internal/platform"
	"github.com/egoist/mygo/internal/unsupported"
)

// shell hands links and files to the system: ArkTS starts the ability that
// opens them.
type shell struct{ unsupported.Shell }

func (shell) OpenExternal(link string) error {
	_, err := callHost("shell.open", map[string]string{"uri": link})
	return err
}

// OpenPath hands a plain filesystem path to the host, which builds the
// file URI itself: a URI the app escapes and glues together is not one the
// system can resolve (it answers with the bundle's own sandbox, never the
// user's documents), and PathEscape also turned every '/' into '%2F'.
func (shell) OpenPath(path string) error {
	_, err := callHost("shell.openPath", map[string]string{"path": path})
	return err
}

func (shell) ShowItemInFolder(path string) {
	_, _ = callHost("shell.showInFolder", map[string]string{"path": path})
}

// TrashItem deletes a file or folder through the host's fileIo, which can
// ask the file manager for a temporary DELETE_MODE grant when the folder's
// persisted READ|WRITE grant isn't enough to unlink an item. HarmonyOS has
// no trash API, so callers ask for confirmation first.
func (shell) TrashItem(path string) error {
	_, err := callHost("shell.removePath", map[string]string{"path": path})
	return err
}

func (b *backend) Shell() platform.Shell { return shell{} }
