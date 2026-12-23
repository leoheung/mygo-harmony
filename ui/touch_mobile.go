//go:build ios || android || js || openharmony

package ui

// Phones and tablets have touch screens, and browsers run on them.
// HarmonyOS's PCs are two-in-ones: their screens take fingers too.
func init() { enableTouch() }
