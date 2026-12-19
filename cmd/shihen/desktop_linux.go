//go:build linux && !android

package main

import (
	"bytes"
	"cmp"
	"context"
	_ "embed"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	shihenui "shihen/internal/ui"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
)

//go:embed tray_omarchy.lua
var trayPlacement string

func prepareTrayFlyout(width int) func() {
	if os.Getenv("HYPRLAND_INSTANCE_SIGNATURE") == "" || os.Getenv("OMARCHY_PATH") == "" {
		return nil
	}
	// Install the one-shot placement before GTK maps the flyout. Wayland
	// ignores SetPosition for top-level windows, including MyGo tray flyouts.
	place := func(opening bool) {
		ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
		defer cancel()
		code := fmt.Sprintf(trayPlacement, opening, os.Getpid(), width)
		if err := exec.CommandContext(ctx, "hyprctl", "eval", code).Run(); err != nil {
			log.Printf("Omarchy tray placement: %v", err)
		}
	}
	place(true)
	// GTK notifies us before committing the resized Wayland surface. Allow
	// Hyprland to apply its center-preserving resize before aligning the edge.
	var pending *time.Timer
	return func() {
		if pending != nil {
			pending.Stop()
		}
		pending = time.AfterFunc(50*time.Millisecond, func() { place(false) })
	}
}

func desktopTheme(ctx context.Context, mode string, tray *mygo.Tray) func(string) {
	home, err := os.UserHomeDir()
	if err != nil || os.Getenv("OMARCHY_PATH") == "" {
		applyThemeSource(mode)
		return applyThemeSource
	}
	current := filepath.Join(home, ".local", "state", "omarchy", "current")
	themeDir := filepath.Join(current, "theme")
	var palette *shihenui.DesktopPalette
	apply := func(next string) {
		mode = next
		if mode == shihenui.ThemeModeSystem && palette != nil {
			shihenui.SetDesktopPalette(palette)
			if palette.Dark {
				mygo.Theme.SetSource(mygo.ThemeDark)
			} else {
				mygo.Theme.SetSource(mygo.ThemeLight)
			}
			return
		}
		shihenui.SetDesktopPalette(nil)
		applyThemeSource(mode)
	}
	refresh := func() {
		palette = readDesktopPalette(filepath.Join(themeDir, "colors.toml"))
		apply(mode)
		// Quickshell doesn't tint pixmaps. Keep the icon legible on the bar
		// even when the application's own light/dark mode is pinned.
		if tray != nil && palette != nil {
			user := readThemeColors(filepath.Join(home, ".config", "omarchy", "shell.toml"), "bar")
			shell := readThemeColors(filepath.Join(themeDir, "shell.toml"), "bar")
			if err := setTrayColor(tray, cmp.Or(user["text"], shell["text"], palette.Foreground)); err != nil {
				log.Printf("Omarchy tray icon: %v", err)
			}
		}
	}
	refresh()
	if _, err := os.Stat(current); os.IsNotExist(err) {
		return apply
	}
	// Omarchy swaps the whole theme directory, so watch its stable parent.
	w, err := mygo.WatchFiles(ctx, current, mygo.FileWatchOptions{
		Recursive: true, Debounce: 120 * time.Millisecond,
		Ignore: func(path string, _ bool) bool {
			return path != "theme" && path != "theme/colors.toml" && path != "theme/shell.toml" && path != "theme.generation"
		},
	})
	if err != nil {
		log.Printf("watch Omarchy theme: %v", err)
		return apply
	}
	go func() {
		defer w.Close()
		for {
			if _, err := w.Next(ctx); err != nil {
				return
			}
			mygo.App.WhenReady(refresh)
		}
	}()
	return apply
}

func setTrayColor(tray *mygo.Tray, hex string) error {
	mask, err := png.Decode(bytes.NewReader(trayIcon))
	if err != nil {
		return err
	}
	c := s.Hex(hex)
	ink := image.NewUniform(color.RGBA{R: c.R, G: c.G, B: c.B, A: 255})
	icon := image.NewNRGBA(mask.Bounds())
	draw.DrawMask(icon, icon.Bounds(), ink, image.Point{}, mask, mask.Bounds().Min, draw.Src)
	var buf bytes.Buffer
	if err := png.Encode(&buf, icon); err != nil {
		return err
	}
	return tray.SetIcon(buf.Bytes(), false)
}

func readThemeColors(path, section string) map[string]string {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	values := make(map[string]string)
	var group string
	for line := range strings.Lines(string(data)) {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[") {
			group, _, _ = strings.Cut(line[1:], "]")
			continue
		}
		if group != section {
			continue
		}
		key, raw, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		value := strings.TrimLeft(strings.TrimSpace(raw), "\"'")
		if i := strings.IndexAny(value, "\"' \t"); i >= 0 {
			value = value[:i]
		}
		if key == "mode" {
			values[key] = value
		} else if len(value) == 7 && value[0] == '#' {
			if _, err := s.ParseHex(value); err == nil {
				values[key] = value
			}
		}
	}
	return values
}

func readDesktopPalette(path string) *shihenui.DesktopPalette {
	// Omarchy's shell accepts named colors and terminal palette entries.
	values := readThemeColors(path, "")
	p := &shihenui.DesktopPalette{
		Background: cmp.Or(values["background"], values["color0"]),
		Foreground: cmp.Or(values["foreground"], values["color7"]),
		Accent:     cmp.Or(values["accent"], values["color4"]),
		Muted:      cmp.Or(values["muted"], values["color8"]),
		Selection:  cmp.Or(values["selection_background"], values["selection"]),
		Red:        cmp.Or(values["red"], values["color1"]),
		Green:      cmp.Or(values["green"], values["color2"]),
		Yellow:     cmp.Or(values["yellow"], values["color3"]),
		Cyan:       cmp.Or(values["cyan"], values["color6"]),
		Dark:       values["mode"] == "dark",
	}
	if p.Background == "" || p.Foreground == "" || p.Accent == "" {
		return nil
	}
	return p
}
