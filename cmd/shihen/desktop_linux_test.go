//go:build linux && !android

package main

import (
	"os"
	"path/filepath"
	"testing"

	shihenui "shihen/internal/ui"
)

func TestReadDesktopPalette(t *testing.T) {
	path := filepath.Join(t.TempDir(), "colors.toml")
	write := func(data string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(`mode = "dark"
background = "#1a1b26"
foreground = "#a9b1d6"
accent = '#7aa2f7' # preferred over color4
color4 = "#7799ff"
color2 = "#9ece6a"
selection = "#292e42"
`)
	want := shihenui.DesktopPalette{
		Background: "#1a1b26", Foreground: "#a9b1d6", Accent: "#7aa2f7",
		Green: "#9ece6a", Selection: "#292e42", Dark: true,
	}
	if got := readDesktopPalette(path); got == nil || *got != want {
		t.Fatalf("palette = %+v, want %+v", got, want)
	}
	write(`background = "#zzzzzz"
foreground = "#35302a"
accent = "#76634c"`)
	if got := readDesktopPalette(path); got != nil {
		t.Fatalf("accepted invalid background: %+v", got)
	}
	write(`[bar]
text = "#9E4F5B"
[popups]
text = "#35302a"`)
	if got := readThemeColors(path, "bar")["text"]; got != "#9E4F5B" {
		t.Fatalf("tray text color = %q", got)
	}
}
