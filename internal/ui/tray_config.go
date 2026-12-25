package ui

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"shihen/internal/domain"
	"shihen/internal/locales"

	s "github.com/egoist/mygo/style"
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

// AppKit system colors, mixed toward the menu bar foreground for small text.
var (
	trayLow    = s.LightDark(s.Hex("#34c759").Mix(s.RGB(0, 0, 0), .40), s.Hex("#30d158").Mix(s.RGB(255, 255, 255), .25))
	trayMedium = s.LightDark(s.Hex("#ffcc00").Mix(s.RGB(0, 0, 0), .46), s.Hex("#ffd600").Mix(s.RGB(255, 255, 255), .25))
	trayHigh   = s.LightDark(s.Hex("#ff383c").Mix(s.RGB(0, 0, 0), .23), s.Hex("#ff4245").Mix(s.RGB(255, 255, 255), .25))
)

// TrayRow represents a menu bar reading. An unset color uses the bar's foreground.
type TrayRow struct {
	Label string
	Value string
	color s.Color
}

func (c TrayConfig) percentage(label string, value *float64, color s.Color) TrayRow {
	if c.HideLabels {
		label = ""
	}
	row := TrayRow{Label: label, Value: fmtShortPct(value)}
	if value != nil && *value >= 0 {
		row.color = color
	}
	return row
}

func trayLoadColor(value *float64) s.Color {
	if value == nil {
		return s.Color{}
	}
	switch pct := math.Round(*value); {
	case pct >= 80:
		return trayHigh
	case pct >= 50:
		return trayMedium
	default:
		return trayLow
	}
}

func trayMemoryColor(pt *domain.SystemPoint) s.Color {
	if pt == nil || pt.MemPressure == nil {
		return s.Color{}
	}
	switch *pt.MemPressure {
	case "normal":
		return trayLow
	case "warning":
		return trayMedium
	case "critical":
		return trayHigh
	}
	return s.Color{}
}

func (c TrayConfig) usageRows(pt *domain.SystemPoint) []TrayRow {
	var rows []TrayRow
	if c.ShowCPU {
		v := ptCPU(pt)
		rows = append(rows, c.percentage("CPU", v, trayLoadColor(v)))
	}
	if c.ShowMem {
		v := ptMemPct(pt)
		var color s.Color
		if runtime.GOOS == "darwin" {
			color = trayMemoryColor(pt)
		} else {
			color = trayLoadColor(v)
		}
		rows = append(rows, c.percentage("MEM", v, color))
	}
	if c.ShowGPU {
		v := ptGPU(pt)
		rows = append(rows, c.percentage("GPU", v, trayLoadColor(v)))
	}
	return rows
}

func (r TrayRow) ink() s.Color {
	if r.color.IsSet() {
		return r.color
	}
	return colInk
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
	Bot TrayRow
}

// BuildTrayColumns builds single or paired readings from the current Snapshot and TrayConfig.
func BuildTrayColumns(snap *domain.Snapshot, cfg TrayConfig) []TrayColumn {
	cfg = cfg.normalized()
	if snap == nil || cfg.Style == TrayStyleIconOnly || !cfg.HasMetrics() {
		return nil
	}
	if cfg.Style == TrayStyleCompact {
		var cols []TrayColumn
		for _, row := range compactRows(snap, cfg) {
			cols = append(cols, TrayColumn{Top: row})
		}
		return cols
	}
	pt := latestSystem(snap)
	scalars := cfg.usageRows(pt)
	if cfg.ShowAI {
		scalars = append(scalars, cfg.percentage("AI", snapAIPct(snap), s.Color{}))
	}

	var cols []TrayColumn
	for i := 0; i < len(scalars); i += 2 {
		col := TrayColumn{Top: scalars[i]}
		if i+1 < len(scalars) {
			col.Bot = scalars[i+1]
		}
		cols = append(cols, col)
	}

	if cfg.ShowNet {
		var tx, rx *float64
		if pt != nil {
			tx, rx = pt.TxBPS, pt.RxBPS
		}
		cols = append(cols, TrayColumn{
			Top: TrayRow{Label: "↑", Value: fmtCompactRate(tx)},
			Bot: TrayRow{Label: "↓", Value: fmtCompactRate(rx)},
		})
	}

	if cfg.ShowDisk {
		var r, w *float64
		if pt != nil {
			r, w = pt.ReadBPS, pt.WriteBPS
		}
		cols = append(cols, TrayColumn{
			Top: TrayRow{Label: "R", Value: fmtCompactRate(r)},
			Bot: TrayRow{Label: "W", Value: fmtCompactRate(w)},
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
	var parts []string
	for _, row := range compactRows(snap, cfg) {
		parts = append(parts, row.text())
	}
	return strings.Join(parts, "  ")
}

func compactRows(snap *domain.Snapshot, cfg TrayConfig) []TrayRow {
	pt := latestSystem(snap)
	rows := cfg.usageRows(pt)
	if pt == nil {
		pt = &domain.SystemPoint{}
	}
	if cfg.ShowNet {
		rows = append(rows, TrayRow{Value: "↓" + fmtCompactRate(pt.RxBPS) + " ↑" + fmtCompactRate(pt.TxBPS)})
	}
	if cfg.ShowDisk {
		rows = append(rows, TrayRow{Value: "R" + fmtCompactRate(pt.ReadBPS) + " W" + fmtCompactRate(pt.WriteBPS)})
	}
	if cfg.ShowAI {
		rows = append(rows, cfg.percentage("AI", snapAIPct(snap), s.Color{}))
	}
	return rows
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
		if col.Bot.Value != "" {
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
		if col.Bot.Value != "" {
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
