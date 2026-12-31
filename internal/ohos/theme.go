//go:build openharmony

package ohos

import (
	"encoding/json"
	"sync"

	"github.com/egoist/mygo/internal/platform"
	"github.com/egoist/mygo/internal/unsupported"
)

// theme follows the system appearance the host reports. The app's own
// override (Theme.SetSource) is kept here: the host has no color mode we
// could set (it never answers theme.set), so IsDark answers from the
// override first and only asks the host what the system says.
type theme struct{ unsupported.Theme }

type themeInfo struct {
	Dark bool `json:"dark"`
}

var (
	themeMu       sync.Mutex
	themeOverride string // the appearance SetSource set last: "", "system", "light" or "dark"
)

func readTheme() themeInfo {
	var t themeInfo
	raw, err := callHost("theme.info", nil)
	if err != nil || len(raw) == 0 {
		return t
	}
	_ = json.Unmarshal(raw, &t)
	return t
}

func (theme) IsDark() bool {
	themeMu.Lock()
	override := themeOverride
	themeMu.Unlock()
	switch override {
	case "light":
		return false
	case "dark":
		return true
	}
	return readTheme().Dark
}

func (theme) SetSource(source string) {
	themeMu.Lock()
	themeOverride = source
	themeMu.Unlock()
	mode := "system"
	switch source {
	case "light":
		mode = "light"
	case "dark":
		mode = "dark"
	}
	_, _ = callHost("theme.set", map[string]string{"mode": mode})
}

func (theme) UIFont() string { return "HarmonyOS Sans" }

func (theme) FontRendering() platform.FontRendering { return platform.FontRendering{} }

func (theme) Preferences() platform.Preferences { return platform.Preferences{} }

func (b *backend) Theme() platform.Theme { return theme{} }
