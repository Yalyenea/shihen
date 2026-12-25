package ui

import (
	"image/color"
	"testing"

	"shihen/internal/domain"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestDesktopPaletteMutedText(t *testing.T) {
	light, dark := makeThemes()
	p := DesktopPalette{Background: "#1a1b26", Foreground: "#a9b1d6", Muted: "#414868"}
	if got := p.theme(dark); textContrast(got.TextMuted, got.Background) < 4.5 {
		t.Errorf("dark palette label contrast too low: %v", got.TextMuted)
	}
	p = DesktopPalette{Background: "#F5E6D3", Foreground: "#35302a", Muted: "#756454"}
	if got := p.theme(light).TextMuted; got != s.Hex(p.Muted) {
		t.Errorf("readable muted color changed to %v", got)
	}
}

func TestDesktopPaletteFollowsOpenWindows(t *testing.T) {
	t.Cleanup(func() { SetDesktopPalette(nil) })
	main := ui.NewTester(Root(newFakeDashboard()), 800, 580)
	t.Cleanup(main.Close)
	panel := ui.NewTester(Flyout(ui.NewSignal[*domain.Snapshot](nil), 0, DefaultTrayConfig(), nil, nil, nil, nil), 348, 560)
	t.Cleanup(panel.Close)
	check := func(hex string) {
		t.Helper()
		bg := s.Hex(hex)
		want := color.RGBA{R: bg.R, G: bg.G, B: bg.B, A: 255}
		for name, window := range map[string]*ui.Tester{"main": main, "panel": panel} {
			window.Frame()
			if got := window.Image().RGBAAt(0, 0); got != want {
				t.Fatalf("%s background = %v, want %s", name, got, hex)
			}
		}
	}
	main.SetDark(false)
	panel.SetDark(false)
	check("#faf7f5")
	p := DesktopPalette{Background: "#F5E6D3", Foreground: "#35302a", Accent: "#76634c", Muted: "#756454"}
	SetDesktopPalette(&p)
	check(p.Background)
	main.SetDark(true)
	panel.SetDark(true)
	check(p.Background)
	p.Background, p.Foreground, p.Accent, p.Dark = "#151d23", "#f4fafd", "#f2ac5b", true
	SetDesktopPalette(&p)
	check(p.Background)
	SetDesktopPalette(nil)
	check("#141319")
}
