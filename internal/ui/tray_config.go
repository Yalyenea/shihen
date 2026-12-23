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
	Style      string `json:"style"`
	HideLabels bool   `json:"hide_labels,omitempty"`
	ShowCPU    bool   `json:"show_cpu"`
	ShowMem    bool   `json:"show_mem"`
	ShowGPU    bool   `json:"show_gpu"`
	ShowNet    bool   `json:"show_net"`
	ShowDisk   bool   `json:"show_disk"`
	ShowAI     bool   `json:"show_ai"`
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

// Visible leaves the saved menu bar selection intact while a monitor is off.
func (c TrayConfig) Visible(off domain.ResourceMask) TrayConfig {
	c.ShowCPU = c.ShowCPU && off&domain.CPU == 0
	c.ShowGPU = c.ShowGPU && off&domain.GPU == 0
	c.ShowMem = c.ShowMem && off&domain.Memory == 0
	c.ShowDisk = c.ShowDisk && off&domain.Disk == 0
	c.ShowNet = c.ShowNet && off&domain.Network == 0
	c.ShowAI = c.ShowAI && off&domain.AIMonitor == 0
	return c
}

// HasMetrics reports whether at least one status bar metric is enabled.
func (c TrayConfig) HasMetrics() bool {
	return c.hasPercentages() || c.ShowNet || c.ShowDisk
}

func (c TrayConfig) hasPercentages() bool {
	return c.ShowCPU || c.ShowMem || c.ShowGPU || c.ShowAI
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

func (c TrayConfig) percentage(label string, value *float64) TrayRow {
	if c.HideLabels {
		label = ""
	}
	return TrayRow{Label: label, Value: fmtShortPct(value)}
}

func (r TrayRow) text() string {
	if r.Label == "" {
		return r.Value
	}
	return r.Label + " " + r.Value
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
		scalars = append(scalars, cfg.percentage("CPU", ptCPU(pt)))
	}
	if cfg.ShowMem {
		scalars = append(scalars, cfg.percentage("MEM", ptMemPct(pt)))
	}
	if cfg.ShowGPU {
		scalars = append(scalars, cfg.percentage("GPU", ptGPU(pt)))
	}
	if cfg.ShowAI {
		scalars = append(scalars, cfg.percentage("AI", snapAIPct(snap)))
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
		parts = append(parts, cfg.percentage("CPU", ptCPU(pt)).text())
	}
	if cfg.ShowMem {
		parts = append(parts, cfg.percentage("MEM", ptMemPct(pt)).text())
	}
	if cfg.ShowGPU {
		parts = append(parts, cfg.percentage("GPU", ptGPU(pt)).text())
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
		parts = append(parts, cfg.percentage("AI", snapAIPct(snap)).text())
	}
	return strings.Join(parts, "  ")
}

// DesktopTrayText provides a one-line panel label and the selected readings
// in a tooltip small enough for the Windows notification area.
func DesktopTrayText(appName string, snap *domain.Snapshot, cfg TrayConfig) (string, string) {
	title := FormatTrayTitleWithConfig(snap, cfg)
	if msg := writeWarning(snap); msg != "" {
		return title, appName + "\n" + msg
	}
	if title == "" {
		return "", appName
	}
	if cfg.Style != TrayStyleStacked {
		return title, appName + "\n" + title
	}
	var top, bottom []string
	for _, col := range BuildTrayColumns(snap, cfg) {
		top = append(top, col.Top.text())
		if col.Bot != nil {
			bottom = append(bottom, col.Bot.text())
		}
	}
	tip := appName + "\n" + strings.Join(top, "  ")
	if len(bottom) > 0 {
		tip += "\n" + strings.Join(bottom, "  ")
	}
	return title, tip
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
		line := col.Top.text()
		if col.Bot != nil {
			line += " / " + col.Bot.text()
		}
		groups = append(groups, line)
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
	if snap == nil || snap.History == nil || len(snap.History.LiveQuotas) == 0 {
		return nil
	}
	for _, q := range snap.History.LiveQuotas {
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
