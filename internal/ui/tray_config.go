package ui

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"

	"shihen/internal/domain"
	"shihen/internal/locales"
)

const (
	TrayStyleStacked  = "stacked"
	TrayStyleCompact  = "compact"
	TrayStyleIconOnly = "icon"
)

// TrayConfig controls which metrics appear in the menu bar and how compactly they render.
type TrayConfig struct {
	Style    string `json:"style"`
	ShowCPU  bool   `json:"show_cpu"`
	ShowMem  bool   `json:"show_mem"`
	ShowGPU  bool   `json:"show_gpu"`
	ShowNet  bool   `json:"show_net"`
	ShowDisk bool   `json:"show_disk"`
	ShowAI   bool   `json:"show_ai"`
}

// DefaultTrayConfig displays CPU and Memory together in the compact 2-row stacked style.
func DefaultTrayConfig() TrayConfig {
	return TrayConfig{
		Style:   TrayStyleStacked,
		ShowCPU: true,
		ShowMem: true,
	}
}

func (c TrayConfig) normalized() TrayConfig {
	switch c.Style {
	case TrayStyleStacked, TrayStyleCompact, TrayStyleIconOnly:
	default:
		c.Style = TrayStyleStacked
	}
	return c
}

// HasMetrics reports whether at least one status bar metric is enabled.
func (c TrayConfig) HasMetrics() bool {
	return c.ShowCPU || c.ShowMem || c.ShowGPU || c.ShowNet || c.ShowDisk || c.ShowAI
}

// LoadTrayConfig reads tray preferences from disk, returning defaults when absent or invalid.
func LoadTrayConfig(path string) TrayConfig {
	b, err := os.ReadFile(path)
	if err != nil {
		return DefaultTrayConfig()
	}
	var cfg TrayConfig
	if err := json.Unmarshal(b, &cfg); err != nil {
		return DefaultTrayConfig()
	}
	return cfg.normalized()
}

// SaveTrayConfig writes tray preferences atomically to disk.
func SaveTrayConfig(path string, cfg TrayConfig) error {
	cfg = cfg.normalized()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// TrayRow represents one label+value line inside a stacked menu bar column.
type TrayRow struct {
	Label string
	Value string
}

// TrayColumn represents a compact vertical column (1 or 2 rows) in the macOS menu bar.
type TrayColumn struct {
	Top TrayRow
	Bot *TrayRow
}

// BuildTrayColumns builds compact vertical column pairs from the current Snapshot and TrayConfig.
func BuildTrayColumns(snap *domain.Snapshot, cfg TrayConfig) []TrayColumn {
	cfg = cfg.normalized()
	if snap == nil || cfg.Style == TrayStyleIconOnly || !cfg.HasMetrics() {
		return nil
	}
	pt := latestSystem(snap)

	var scalars []TrayRow
	if cfg.ShowCPU {
		scalars = append(scalars, TrayRow{Label: "CPU", Value: fmtShortPct(ptCPU(pt))})
	}
	if cfg.ShowMem {
		scalars = append(scalars, TrayRow{Label: "MEM", Value: fmtShortPct(ptMemPct(pt))})
	}
	if cfg.ShowGPU {
		scalars = append(scalars, TrayRow{Label: "GPU", Value: fmtShortPct(ptGPU(pt))})
	}
	if cfg.ShowAI {
		scalars = append(scalars, TrayRow{Label: "AI", Value: fmtShortPct(snapAIPct(snap))})
	}

	var cols []TrayColumn
	for i := 0; i < len(scalars); i += 2 {
		col := TrayColumn{Top: scalars[i]}
		if i+1 < len(scalars) {
			bot := scalars[i+1]
			col.Bot = &bot
		}
		cols = append(cols, col)
	}

	if cfg.ShowNet {
		var tx, rx *float64
		if pt != nil {
			tx, rx = pt.TxBPS, pt.RxBPS
		}
		bot := TrayRow{Label: "↓", Value: fmtCompactRate(rx)}
		cols = append(cols, TrayColumn{
			Top: TrayRow{Label: "↑", Value: fmtCompactRate(tx)},
			Bot: &bot,
		})
	}

	if cfg.ShowDisk {
		var r, w *float64
		if pt != nil {
			r, w = pt.ReadBPS, pt.WriteBPS
		}
		bot := TrayRow{Label: "W", Value: fmtCompactRate(w)}
		cols = append(cols, TrayColumn{
			Top: TrayRow{Label: "R", Value: fmtCompactRate(r)},
			Bot: &bot,
		})
	}

	return cols
}

// FormatTrayTitleWithConfig builds an ultra-compact single-line status bar string.
func FormatTrayTitleWithConfig(snap *domain.Snapshot, cfg TrayConfig) string {
	cfg = cfg.normalized()
	if snap == nil || cfg.Style == TrayStyleIconOnly || !cfg.HasMetrics() {
		return ""
	}
	pt := latestSystem(snap)

	var parts []string
	if cfg.ShowCPU {
		parts = append(parts, "CPU "+fmtShortPct(ptCPU(pt)))
	}
	if cfg.ShowMem {
		parts = append(parts, "MEM "+fmtShortPct(ptMemPct(pt)))
	}
	if cfg.ShowGPU {
		parts = append(parts, "GPU "+fmtShortPct(ptGPU(pt)))
	}
	if pt == nil {
		pt = &domain.SystemPoint{}
	}
	if cfg.ShowNet {
		parts = append(parts, "↓"+fmtCompactRate(pt.RxBPS)+" ↑"+fmtCompactRate(pt.TxBPS))
	}
	if cfg.ShowDisk {
		parts = append(parts, "R"+fmtCompactRate(pt.ReadBPS)+" W"+fmtCompactRate(pt.WriteBPS))
	}
	if cfg.ShowAI {
		parts = append(parts, "AI "+fmtShortPct(snapAIPct(snap)))
	}
	return strings.Join(parts, "  ")
}

// FormatTrayPreview formats a concise human-readable preview for the Settings page.
func FormatTrayPreview(snap *domain.Snapshot, cfg TrayConfig) string {
	cfg = cfg.normalized()
	if cfg.Style == TrayStyleIconOnly || !cfg.HasMetrics() {
		return locales.IconPreview()
	}
	if cfg.Style == TrayStyleCompact {
		if s := FormatTrayTitleWithConfig(snap, cfg); s != "" {
			return s
		}
		return "—"
	}
	cols := BuildTrayColumns(snap, cfg)
	if len(cols) == 0 {
		return "—"
	}
	var groups []string
	for _, col := range cols {
		if col.Bot != nil {
			groups = append(groups, fmt.Sprintf("%s %s / %s %s", col.Top.Label, col.Top.Value, col.Bot.Label, col.Bot.Value))
		} else {
			groups = append(groups, fmt.Sprintf("%s %s", col.Top.Label, col.Top.Value))
		}
	}
	return strings.Join(groups, "   ")
}

func ptCPU(pt *domain.SystemPoint) *float64 {
	if pt == nil {
		return nil
	}
	return pt.CPUPct
}

func ptGPU(pt *domain.SystemPoint) *float64 {
	if pt == nil {
		return nil
	}
	return pt.GPUPct
}

func ptMemPct(pt *domain.SystemPoint) *float64 {
	if pt == nil || pt.MemUsed == nil || pt.MemTotal == nil || *pt.MemTotal <= 0 {
		return nil
	}
	v := float64(*pt.MemUsed) * 100 / float64(*pt.MemTotal)
	return &v
}

func snapAIPct(snap *domain.Snapshot) *float64 {
	if snap == nil || snap.History == nil || len(snap.History.Quotas) == 0 {
		return nil
	}
	for _, q := range snap.History.Quotas {
		if q.Remaining != nil && q.Unit != nil && *q.Unit == "percent" {
			return q.Remaining
		}
	}
	return nil
}

func fmtShortPct(p *float64) string {
	if p == nil || math.IsNaN(*p) || *p < 0 {
		return "—"
	}
	return fmt.Sprintf("%.0f%%", math.Round(*p))
}

func fmtCompactRate(bps *float64) string {
	if bps == nil || math.IsNaN(*bps) || *bps < 0 {
		return "—"
	}
	v := *bps
	switch {
	case v >= 1024*1024*1024:
		return fmt.Sprintf("%.1fG", v/(1024*1024*1024))
	case v >= 100*1024*1024:
		return fmt.Sprintf("%.0fM", v/(1024*1024))
	case v >= 1024*1024:
		return fmt.Sprintf("%.1fM", v/(1024*1024))
	case v >= 1024:
		return fmt.Sprintf("%.0fK", v/1024)
	default:
		return fmt.Sprintf("%.0fB", v)
	}
}
