package ui

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"shihen/internal/domain"
	"shihen/internal/locales"
	"shihen/internal/remote"

	s "github.com/egoist/mygo/style"
)

const (
	TrayStyleStacked  = "stacked"
	TrayStyleCompact  = "compact"
	TrayStyleIconOnly = "icon"
)

// TrayConfig controls which metrics appear in the menu bar and how compactly they render.
type TrayConfig struct {
	TrayAgentMemory   bool                `json:"tray_agent_memory,omitempty"`
	QuickAgentMemory  bool                `json:"quick_agent_memory,omitempty"`
	Style             string              `json:"style"`
	QuickHidden       domain.ResourceMask `json:"quick_hidden,omitempty"`
	HideRanking       bool                `json:"hide_ranking,omitempty"`
	DeviceHidden      domain.ResourceMask `json:"device_hidden,omitempty"`
	HiddenRows        []string            `json:"hidden_rows,omitempty"`
	HideDevices       bool                `json:"hide_devices,omitempty"`
	HideLabels        bool                `json:"hide_labels,omitempty"`
	ShowTemperatures  bool                `json:"show_temperatures,omitempty"`
	QuickTemperatures bool                `json:"quick_temperatures,omitempty"`
	TrayTemperatures  bool                `json:"tray_temperatures,omitempty"`
	ShowCPU           bool                `json:"show_cpu"`
	ShowMem           bool                `json:"show_mem"`
	ShowGPU           bool                `json:"show_gpu"`
	ShowNet           bool                `json:"show_net"`
	ShowDisk          bool                `json:"show_disk"`
	ShowAI            bool                `json:"show_ai"`
	ShowTokens        bool                `json:"show_tokens,omitempty"`
	TokenRange        domain.Range        `json:"token_range,omitempty"`
	Order             trayOrder           `json:"metric_order,omitzero"`
	RankBy            domain.ResourceMask `json:"rank_by,omitzero"`
	Rows              int                 `json:"compact_rows,omitzero"`
}

// DefaultTrayConfig displays CPU and Memory together in the compact 2-row stacked style.
func DefaultTrayConfig() TrayConfig {
	return TrayConfig{
		Style:      TrayStyleStacked,
		TokenRange: domain.Today,
		ShowCPU:    true,
		ShowMem:    true,
		Rows:       5,
		RankBy:     domain.CPU,
	}
}

func (c TrayConfig) normalized() TrayConfig {
	switch c.Style {
	case TrayStyleStacked, TrayStyleCompact, TrayStyleIconOnly:
	default:
		c.Style = TrayStyleStacked
	}
	switch c.TokenRange {
	case domain.Last24Hours, domain.Days7, domain.Days30:
	default:
		c.TokenRange = domain.Today
	}
	if !c.Order.valid() {
		c.Order = trayOrder{}
	}
	switch c.Rows {
	case 3, 5, 8:
	default:
		c.Rows = 5
	}
	if c.RankBy&domain.AppMetrics == 0 || c.RankBy&(c.RankBy-1) != 0 {
		c.RankBy = domain.CPU
	}
	return c
}

// Without an explicit order, keep the original pairing of percentages in two lines.
type trayOrder [6]domain.ResourceMask

func (order trayOrder) valid() bool {
	var seen domain.ResourceMask
	for _, kind := range order {
		if kind == 0 || kind&(kind-1) != 0 || seen&kind != 0 {
			return false
		}
		seen |= kind
	}
	return seen == domain.AppMetrics|domain.AIMonitor
}

func (c TrayConfig) order() trayOrder {
	if c.Order.valid() {
		return c.Order
	}
	if c.Style == TrayStyleStacked {
		return trayOrder{domain.CPU, domain.Memory, domain.GPU, domain.AIMonitor, domain.Network, domain.Disk}
	}
	return trayOrder{domain.CPU, domain.Memory, domain.GPU, domain.Network, domain.Disk, domain.AIMonitor}
}

// Visible leaves the saved menu bar selection intact while a monitor is off.
func (c TrayConfig) Visible(off domain.ResourceMask) TrayConfig {
	c.ShowCPU = c.ShowCPU && off&domain.CPU == 0
	c.ShowGPU = c.ShowGPU && off&domain.GPU == 0
	c.ShowMem = c.ShowMem && off&domain.Memory == 0
	c.ShowDisk = c.ShowDisk && off&domain.Disk == 0
	c.ShowNet = c.ShowNet && off&domain.Network == 0
	c.ShowTokens = c.ShowTokens && off&domain.AIMonitor == 0
	c.ShowAI = c.ShowAI && off&domain.AIMonitor == 0
	c.TrayAgentMemory = c.TrayAgentMemory && off&agentMemoryMonitors == 0
	c.QuickAgentMemory = c.QuickAgentMemory && off&agentMemoryMonitors == 0
	c.TrayTemperatures = c.TrayTemperatures && off&domain.Thermal == 0
	return c
}

// LiveMetrics includes the readings used by the macOS hover tooltip.
func (c TrayConfig) LiveMetrics(panel bool, peers []remote.Device) domain.ResourceMask {
	var live domain.ResourceMask
	if c.TrayAgentMemory && c.Style != TrayStyleIconOnly || c.QuickAgentMemory && panel {
		live |= domain.Memory | domain.ActivityMonitor
	}
	if c.Style != TrayStyleIconOnly {
		if c.ShowTokens {
			live |= domain.AIMonitor
		}
		if c.TrayTemperatures {
			live |= domain.Thermal
		}
		for _, kind := range c.order() {
			if *c.metricFlag(kind) {
				live |= kind
			}
		}
	}
	if runtime.GOOS == "darwin" || panel {
		live |= domain.AppMetrics &^ c.QuickHidden
		if !c.HideRanking {
			live |= domain.ActivityMonitor | domain.CPU | domain.Memory
			if panel {
				live |= domain.AppMetrics
			}
		}
	}
	if panel {
		live |= domain.Power &^ c.QuickHidden
		if !slices.Contains(c.HiddenRows, remote.TotalID) && c.showDeviceRows(peers) {
			live |= domain.AppMetrics
		}
	}
	return live
}

func (c TrayConfig) TrayQuery(panel bool, off domain.ResourceMask) domain.TrayQuery {
	q := domain.TrayQuery{
		Activity: panel && (off|c.QuickHidden)&domain.ActivityMonitor == 0,
		AI:       panel && (off|c.QuickHidden)&domain.AIMonitor == 0,
		Quotas:   c.Style != TrayStyleIconOnly && c.ShowAI && off&domain.AIMonitor == 0,
	}
	if c.Style != TrayStyleIconOnly && c.ShowTokens && off&domain.AIMonitor == 0 {
		q.TokenRange = c.normalized().TokenRange
	}
	return q
}

// HasMetrics reports whether at least one status bar metric is enabled.
func (c TrayConfig) HasMetrics() bool {
	return c.hasMetricLabels() || c.TrayAgentMemory || c.ShowNet || c.ShowDisk || c.TrayTemperatures
}

func (c TrayConfig) hasMetricLabels() bool {
	return c.ShowCPU || c.ShowMem || c.ShowGPU || c.ShowAI || c.ShowTokens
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
	trayWarning = s.LightDark(amberLight, amberDark)
	trayLow     = s.LightDark(s.Hex("#34c759").Mix(s.RGB(0, 0, 0), .40), s.Hex("#30d158").Mix(s.RGB(255, 255, 255), .25))
	trayMedium  = s.LightDark(s.Hex("#ffcc00").Mix(s.RGB(0, 0, 0), .46), s.Hex("#ffd600").Mix(s.RGB(255, 255, 255), .25))
	trayHigh    = s.LightDark(s.Hex("#ff383c").Mix(s.RGB(0, 0, 0), .23), s.Hex("#ff4245").Mix(s.RGB(255, 255, 255), .25))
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

func (c *TrayConfig) metricFlag(kind domain.ResourceMask) *bool {
	switch kind {
	case domain.CPU:
		return &c.ShowCPU
	case domain.Memory:
		return &c.ShowMem
	case domain.GPU:
		return &c.ShowGPU
	case domain.AIMonitor:
		return &c.ShowAI
	case domain.Network:
		return &c.ShowNet
	case domain.Disk:
		return &c.ShowDisk
	}
	panic("invalid tray metric")
}

// TrayFrame is shared by the native tray and its settings preview. The
// engine's snapshot is immutable and never records temperature history.
func (cfg TrayConfig) TrayFrame(snap *domain.Snapshot, devices *remote.Monitor, off domain.ResourceMask) *domain.Snapshot {
	if snap == nil || devices == nil || cfg.Style == TrayStyleIconOnly || !cfg.TrayTemperatures {
		return snap
	}
	frame := *snap
	frame.Temperatures = devices.Temperatures(off)
	return &frame
}

func (cfg TrayConfig) trayTemperatures(snap *domain.Snapshot, add func(TrayRow)) {
	if !cfg.TrayTemperatures {
		return
	}
	for _, item := range []struct {
		label string
		temp  float64
	}{{"CPU", snap.Temperatures.CPU}, {"MEM", snap.Temperatures.Memory}, {"GPU", snap.Temperatures.GPU}} {
		if item.temp > 0 {
			add(TrayRow{Label: item.label, Value: fmt.Sprintf("%.0f°C", item.temp)})
		}
	}
}

// BuildTrayColumns builds single or paired readings from the current Snapshot and TrayConfig.
func BuildTrayColumns(snap *domain.Snapshot, cfg TrayConfig) []TrayColumn {
	cfg = cfg.normalized()
	var warning []TrayColumn
	if snap != nil && slices.ContainsFunc(snap.Agents.Alerts, func(e domain.AgentAlert) bool { return !e.Seen }) {
		warning = []TrayColumn{{Top: TrayRow{Value: "●", color: trayWarning}}}
	}
	if snap == nil || cfg.Style == TrayStyleIconOnly || !cfg.HasMetrics() {
		return nil
	}
	pt := latestSystem(snap)
	if pt == nil {
		pt = &domain.SystemPoint{}
	}
	stacked := cfg.Style == TrayStyleStacked
	var cols []TrayColumn
	// Paired rates always occupy a whole column. Pair adjacent single readings
	// only, so a user's order is never rearranged to fill a gap.
	single := func(row TrayRow) {
		if n := len(cols); stacked && n > 0 && cols[n-1].Bot.Value == "" {
			cols[n-1].Bot = row
			return
		}
		cols = append(cols, TrayColumn{Top: row})
	}
	for _, kind := range cfg.order() {
		switch kind {
		case domain.CPU:
			if cfg.ShowCPU {
				single(cfg.percentage("CPU", pt.CPUPct, trayLoadColor(pt.CPUPct)))
			}
		case domain.Memory:
			if cfg.ShowMem {
				v := ptMemPct(pt)
				color := trayLoadColor(v)
				if runtime.GOOS == "darwin" {
					color = trayMemoryColor(pt)
				}
				single(cfg.percentage("MEM", v, color))
			}
		case domain.GPU:
			if cfg.ShowGPU {
				single(cfg.percentage("GPU", pt.GPUPct, trayLoadColor(pt.GPUPct)))
			}
		case domain.AIMonitor:
			if cfg.ShowAI {
				single(cfg.percentage("AI", snapAIPct(snap), s.Color{}))
			}
			if cfg.ShowTokens {
				row := TrayRow{Value: "—"}
				if !cfg.HideLabels {
					row.Label = "TOK"
				}
				if h := snap.History; h != nil && h.TrayTokenRange == cfg.TokenRange {
					row.Value = fmtCount(h.TrayTokens)
				}
				single(row)
			}
		case domain.Network:
			if !cfg.ShowNet {
				continue
			}
			rx, tx := fmtCompactRate(pt.RxBPS), fmtCompactRate(pt.TxBPS)
			col := TrayColumn{Top: TrayRow{Value: "↓" + rx + " ↑" + tx}}
			if stacked {
				col = TrayColumn{Top: TrayRow{Label: "↑", Value: tx}, Bot: TrayRow{Label: "↓", Value: rx}}
			}
			cols = append(cols, col)
		case domain.Disk:
			if !cfg.ShowDisk {
				continue
			}
			r, w := fmtCompactRate(pt.ReadBPS), fmtCompactRate(pt.WriteBPS)
			col := TrayColumn{Top: TrayRow{Value: "R" + r + " W" + w}}
			if stacked {
				col = TrayColumn{Top: TrayRow{Label: "R", Value: r}, Bot: TrayRow{Label: "W", Value: w}}
			}
			cols = append(cols, col)
		}
	}
	if cfg.TrayAgentMemory {
		single(trayAgentMemory(snap, cfg))
	}
	cfg.trayTemperatures(snap, single)
	return append(cols, warning...)
}

// FormatTrayTitleWithConfig builds an ultra-compact single-line status bar string.
func FormatTrayTitleWithConfig(snap *domain.Snapshot, cfg TrayConfig) string {
	cfg = cfg.normalized()
	if snap == nil || cfg.Style == TrayStyleIconOnly || !cfg.HasMetrics() {
		return ""
	}
	cfg.Style = TrayStyleCompact
	var parts []string
	for _, col := range BuildTrayColumns(snap, cfg) {
		parts = append(parts, col.Top.text())
	}
	return strings.Join(parts, "  ")
}

// DesktopTrayText provides a one-line panel label and the selected readings
// in a tooltip small enough for the Windows notification area.
func DesktopTrayText(appName string, snap *domain.Snapshot, cfg TrayConfig) (string, string) {
	title := FormatTrayTitleWithConfig(snap, cfg)
	if msg := agentWarning(snap); msg != "" {
		appName += "\n" + msg
	}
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
