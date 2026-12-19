package ui

import (
	"testing"

	"shihen/internal/domain"
)

func TestDesktopTrayText(t *testing.T) {
	snap := sampleSnapshot(0)
	cfg := DefaultTrayConfig()
	title, tip := DesktopTrayText("Shihen", snap, cfg)
	if title != "CPU 21%  MEM 50%" || tip != "Shihen\nCPU 21%\nMEM 50%" {
		t.Fatal(title, tip)
	}
	cfg.Style = TrayStyleCompact
	cfg.HideLabels = true
	title, tip = DesktopTrayText("Shihen", snap, cfg.Visible(domain.CPU))
	if title != "50%" || tip != "Shihen\n50%" {
		t.Fatal(title, tip)
	}
	for _, c := range []TrayConfig{cfg.Visible(domain.SystemMetrics), {Style: TrayStyleIconOnly, ShowCPU: true}} {
		if title, tip := DesktopTrayText("Shihen", snap, c); title != "" || tip != "Shihen" {
			t.Fatal(title, tip)
		}
	}
}
