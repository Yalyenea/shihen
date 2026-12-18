//go:build !darwin || ios

package ui

// RenderTrayStacked is macOS-specific; non-Darwin platforms use compact text or the static tray icon.
func RenderTrayStacked(_ []TrayColumn) ([]byte, int, int, bool) {
	return nil, 0, 0, false
}
