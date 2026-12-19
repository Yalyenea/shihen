//go:build (linux && !android) || windows

package collector

import (
	"runtime"
	"strings"

	"shihen/internal/domain"
)

// Index by PC physical position (evdev numbering), not the character produced
// by a keyboard layout or IME. Values are Shihen's existing heatmap cells.
var pcCells = [...]int16{
	-1, 53, 18, 19, 20, 21, 23, 22, 26, 28, 25, 29, 27, 24, 51, 48, // Esc through Tab
	12, 13, 14, 15, 17, 16, 32, 34, 31, 35, 33, 30, 36, 59, 0, 1,
	2, 3, 5, 4, 38, 40, 37, 41, 39, 50, 56, 42, 6, 7, 8, 9,
	11, 45, 46, 43, 47, 44, 60, 67, 58, 49, 57, 122, 120, 99, 118, 96,
	97, 98, 100, 101, 109, 71, -1, 89, 91, 92, 78, 86, 87, 88, 69, 83,
	84, 85, 82, 65, -1, -1, 10, 103, 111, -1, -1, -1, -1, -1, -1, -1,
	76, 62, 75, -1, 61, -1, 115, 126, 116, 123, 124, 119, 125, 121, 114, 117,
	-1, -1, -1, -1, -1, 81, -1, -1, -1, -1, -1, -1, -1, 55, 54, -1,
}

var pcModifiers = [4][2]int{{42, 54}, {29, 97}, {56, 100}, {125, 126}}

func pcCombo(code int64, flags uint64) string {
	key := keyCodeLabels[code]
	switch code {
	case 36, 76:
		key = "Enter"
	case 51:
		key = "Backspace"
	case 114:
		key = "Insert"
	case 117:
		key = "Delete"
	}
	if key == "" {
		return ""
	}
	var b strings.Builder
	if flags&control != 0 {
		b.WriteString("Ctrl+")
	}
	if flags&option != 0 {
		b.WriteString("Alt+")
	}
	if flags&shift != 0 {
		b.WriteString("Shift+")
	}
	if flags&command != 0 {
		if runtime.GOOS == "windows" {
			b.WriteString("Win+")
		} else {
			b.WriteString("Super+")
		}
	}
	b.WriteString(key)
	return b.String()
}

// The low seven bits select a histogram cell; the next four encode the
// Shift/Ctrl/Alt/Super mask. Merge both hands into the same shortcut.
func addPCBucket(m *domain.KeyMinute, bin int, hits int64) {
	cell := pcCells[bin&127]
	if cell < 0 {
		m.Counts.Other += hits
		return
	}
	addKeyBucket(m, int64(cell), uint64(bin>>7)*shift, hits, control, pcCombo)
}
