//go:build !darwin || ios

package ui

// RenderTray is macOS-specific; non-Darwin platforms use compact text or the static tray icon.
func RenderTray(_ []TrayColumn, _ string, _ bool) ([]byte, int, int, bool) {
	return nil, 0, 0, false
}
