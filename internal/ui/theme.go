package ui

import (
	"fmt"
	"math"
	"strings"
	"time"

	"shihen/internal/domain"
	"shihen/internal/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Calm, airy, borderless palette.
var (
	colCanvas   = s.LightDark(s.Hex("#faf7f5"), s.Hex("#141319"))
	colHover    = s.LightDark(s.RGBA(56, 48, 74, 0.055), s.RGBA(255, 255, 255, 0.068))
	colActiveBg = s.LightDark(s.RGBA(79, 68, 112, 0.095), s.RGBA(182, 174, 228, 0.14))
	colTrack    = s.LightDark(s.RGBA(56, 48, 74, 0.075), s.RGBA(255, 255, 255, 0.085))
	colInk      = s.LightDark(s.Hex("#322c42"), s.Hex("#efecf6"))
	colMuted    = s.LightDark(s.Hex("#7b748c"), s.Hex("#938da3"))
	colSubtle   = s.LightDark(s.Hex("#a69fb6"), s.Hex("#666078"))
	colAccent   = s.LightDark(s.Hex("#5e528c"), s.Hex("#a197db"))
	colTeal     = s.LightDark(s.Hex("#2a8c7a"), s.Hex("#4ec7b0"))
	colAmber    = s.LightDark(s.Hex("#c47c24"), s.Hex("#ebb360"))
	colRose     = s.LightDark(s.Hex("#c44968"), s.Hex("#ea7a96"))
	colCyan     = s.LightDark(s.Hex("#3a83a8"), s.Hex("#64b6e0"))
	colBarIdle  = s.LightDark(s.RGBA(56, 48, 74, 0.16), s.RGBA(255, 255, 255, 0.16))
	colWarnBg   = s.LightDark(s.RGBA(196, 124, 36, 0.09), s.RGBA(235, 179, 96, 0.13))
	colDangerBg = s.LightDark(s.RGBA(196, 73, 104, 0.09), s.RGBA(234, 122, 150, 0.14))
)

// Pure typographic styles — zero cards, zero borders, zero dividers.
var (
	stSecTitle = s.Of(
		s.FontSize(15),
		s.FontWeight(s.Semibold),
		s.TextColor(colInk),
		s.NoWrap(true),
	)
	stMicroLabel = s.Of(
		s.FontSize(12),
		s.FontWeight(s.Medium),
		s.TextColor(colMuted),
		s.NoWrap(true),
	)
	stKPIVal = s.Of(
		s.FontSize(26),
		s.FontWeight(s.Semibold),
		s.TextColor(colInk),
		s.LetterSpacing(-0.4),
		s.NoWrap(true),
	)
	stBody = s.Of(
		s.FontSize(13),
		s.TextColor(colInk),
	)
	stMuted = s.Of(
		s.FontSize(12),
		s.TextColor(colMuted),
	)
	stSubtle = s.Of(
		s.FontSize(11),
		s.TextColor(colSubtle),
	)
	stNum = s.Of(
		s.FontSize(13),
		s.FontWeight(s.Medium),
		s.TextColor(colInk),
		s.NoWrap(true),
	)
	stNumMuted = s.Of(
		s.FontSize(12),
		s.TextColor(colMuted),
		s.NoWrap(true),
	)
	stTopTab = s.Of(
		s.Padding(6, 11),
		s.Radius(8),
		s.FontSize(14),
		s.FontWeight(s.Medium),
		s.TextColor(colMuted),
		s.Cursor(s.CursorPointer),
		s.Hover(s.TextColor(colInk), s.Background(colHover)),
	)
	stTopTabActive = s.Of(
		s.FontWeight(s.Semibold),
		s.TextColor(colInk),
		s.Hover(s.TextColor(colInk), s.Background(colHover)),
	)
	stRangeTab = s.Of(
		s.Padding(5, 10),
		s.Radius(8),
		s.FontSize(12),
		s.FontWeight(s.Medium),
		s.TextColor(colMuted),
		s.Cursor(s.CursorPointer),
		s.Hover(s.TextColor(colInk), s.Background(colHover)),
	)
	stRangeTabActive = s.Of(
		s.TextColor(colInk),
		s.FontWeight(s.Semibold),
		s.Background(colActiveBg),
		s.Hover(s.TextColor(colInk), s.Background(colActiveBg)),
	)
	stIconBtn = s.Of(
		s.Width(34),
		s.Height(32),
		s.Radius(8),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.TextColor(colMuted),
		s.Cursor(s.CursorPointer),
		s.Hover(s.Background(colHover), s.TextColor(colInk)),
	)
	stSideRow = s.Of(
		s.Width(s.Fill),
		s.Height(38),
		s.Padding(0, 12),
		s.Radius(10),
		s.Gap(11),
		s.Align(s.Center),
		s.TextColor(colMuted),
		s.Cursor(s.CursorPointer),
		s.Hover(s.Background(colHover), s.TextColor(colInk)),
	)
	stSideRowActive = s.Of(
		s.Background(colActiveBg),
		s.TextColor(colInk),
		s.FontWeight(s.Semibold),
		s.Hover(s.Background(colActiveBg), s.TextColor(colInk)),
	)
	stInlineLink = s.Of(
		s.Padding(4, 8),
		s.Radius(7),
		s.FontSize(12),
		s.FontWeight(s.Medium),
		s.TextColor(colMuted),
		s.NoWrap(true),
		s.Cursor(s.CursorPointer),
		s.Hover(s.Background(colHover), s.TextColor(colInk)),
	)
	stActionBtn = s.Of(
		s.Padding(6, 11),
		s.Radius(8),
		s.FontSize(12),
		s.FontWeight(s.Medium),
		s.TextColor(colInk),
		s.Background(colActiveBg),
		s.NoWrap(true),
		s.Cursor(s.CursorPointer),
		s.Hover(s.Background(colHover), s.TextColor(colInk)),
	)
	stDangerBtn = s.Of(
		s.Padding(6, 11),
		s.Radius(8),
		s.FontSize(12),
		s.FontWeight(s.Medium),
		s.TextColor(colRose),
		s.NoWrap(true),
		s.Cursor(s.CursorPointer),
		s.Hover(s.Background(colDangerBg), s.TextColor(colRose)),
	)
)

var (
	icoSidebar  = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.35" stroke-linecap="round" stroke-linejoin="round"><rect x="1.75" y="2.75" width="12.5" height="10.5" rx="2"/><path d="M5.75 2.75v10.5"/></svg>`))
	icoOverview = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round"><rect x="2" y="2" width="5" height="5" rx="1.2"/><rect x="9" y="2" width="5" height="5" rx="1.2"/><rect x="2" y="9" width="5" height="5" rx="1.2"/><rect x="9" y="9" width="5" height="5" rx="1.2"/></svg>`))
	icoApps     = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round"><rect x="2" y="3" width="12" height="10" rx="1.8"/><path d="M2 6h12"/></svg>`))
	icoKeys     = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round"><rect x="1.5" y="3.5" width="13" height="9" rx="1.8"/><path d="M4.2 6.5h1M7.5 6.5h1M10.8 6.5h1.2M4.5 9.5h7"/></svg>`))
	icoSystem   = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round"><path d="M1.5 8.5h3l1.7-4.5 2.6 8 1.7-3.5h4"/></svg>`))
	icoAI       = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round"><path d="M8 1.8l1.5 4.2 4.2 1.5-4.2 1.5L8 13.2 6.5 9 2.3 7.5 6.5 6z"/></svg>`))
	icoSettings = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round"><path d="M2.5 4.5h11M2.5 8h11M2.5 11.5h11"/><circle cx="5.5" cy="4.5" r="1.3" fill="currentColor"/><circle cx="10.5" cy="8" r="1.3" fill="currentColor"/><circle cx="6.5" cy="11.5" r="1.3" fill="currentColor"/></svg>`))
)

func makeThemes() (*ui.Theme, *ui.Theme) {
	light := *ui.LightTheme()
	light.Background = s.Hex("#faf7f5")
	light.Surface = s.Hex("#f3efec")
	light.SurfaceHover = s.Hex("#eae5e1")
	light.Border = s.RGBA(56, 48, 74, 0.08)
	light.Text = s.Hex("#322c42")
	light.TextMuted = s.Hex("#7b748c")
	light.Accent = s.Hex("#5e528c")
	light.AccentHover = s.Hex("#4d4375")
	light.AccentPressed = s.Hex("#3f3661")
	light.Radius = 10
	light.Spacing = 4
	light.FontSize = 13

	dark := *ui.DarkTheme()
	dark.Background = s.Hex("#141319")
	dark.Surface = s.Hex("#1d1b24")
	dark.SurfaceHover = s.Hex("#25232e")
	dark.Border = s.RGBA(255, 255, 255, 0.08)
	dark.Text = s.Hex("#efecf6")
	dark.TextMuted = s.Hex("#938da3")
	dark.Accent = s.Hex("#a197db")
	dark.AccentHover = s.Hex("#8e83cc")
	dark.AccentPressed = s.Hex("#796dbb")
	dark.Radius = 10
	dark.Spacing = 4
	dark.FontSize = 13
	return &light, &dark
}

func sectionHeader(title string, right func()) {
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
		ui.Text(title).Style(stSecTitle)
		ui.Spacer()
		if right != nil {
			right()
		}
	})
}

func sectionGrid(gap float32) s.Attr {
	return s.Of(s.Width(s.Fill), s.Columns(s.Repeat(2, s.Fr(1))), s.Gap(gap),
		s.When(narrowWindow(), s.Columns(s.Repeat(1, s.Fr(1))), s.Gap(24)))
}

func metricGrid() s.Attr {
	return s.Of(s.Columns(s.Repeat(4, s.Fr(1))), s.Gap(16),
		s.When(narrowWindow(), s.Columns(s.Repeat(2, s.Fr(1))), s.Gap(8)))
}

func metricRow(cells func()) {
	ui.Box().Style(
		s.Width(s.Fill),
		s.Margin(0, -10, 0, -10),
		metricGrid(),
	).Children(cells)
}

func kpi(label string, value func() string, onClick func()) {
	cell := ui.Column().Style(s.Width(s.Fill), s.Padding(8, 10), s.Radius(10), s.Gap(6))
	if onClick != nil {
		cell.Style(s.Cursor(s.CursorPointer), s.Hover(s.Background(colHover)))
		cell.OnClick(onClick)
	}
	cell.Children(func() {
		ui.Text(label).Style(stMicroLabel)
		ui.Text(value).Style(stKPIVal)
	})
}

// Formatting helpers.
func fmtDurationMS(ms int64) string {
	if ms <= 0 {
		return "0m"
	}
	sec := ms / 1000
	if sec < 60 {
		return fmt.Sprintf("%ds", sec)
	}
	min := sec / 60
	if min < 60 {
		return fmt.Sprintf("%dm", min)
	}
	h := min / 60
	m := min % 60
	if m == 0 {
		return fmt.Sprintf("%dh", h)
	}
	return fmt.Sprintf("%dh %02dm", h, m)
}

func fmtCount(n int64) string {
	switch {
	case n >= 1_000_000_000:
		return fmt.Sprintf("%.2fB", float64(n)/1e9)
	case n >= 1_000_000:
		return fmt.Sprintf("%.2fM", float64(n)/1e6)
	case n >= 10_000:
		return fmt.Sprintf("%.1fK", float64(n)/1e3)
	case n >= 1_000:
		return fmt.Sprintf("%d,%03d", n/1000, n%1000)
	default:
		return fmt.Sprintf("%d", n)
	}
}

func fmtBytes(b int64) string {
	if b < 0 {
		return "—"
	}
	const unit = 1024.0
	v := float64(b)
	switch {
	case v >= unit*unit*unit*unit:
		return fmt.Sprintf("%.2f TB", v/(unit*unit*unit*unit))
	case v >= unit*unit*unit:
		return fmt.Sprintf("%.1f GB", v/(unit*unit*unit))
	case v >= unit*unit:
		return fmt.Sprintf("%.0f MB", v/(unit*unit))
	case v >= unit:
		return fmt.Sprintf("%.0f KB", v/unit)
	default:
		return fmt.Sprintf("%d B", b)
	}
}

// fmtDiskBytes formats storage capacity in base-1000 GB/TB to match macOS Finder and Storage settings.
func fmtDiskBytes(b int64) string {
	if b < 0 {
		return "—"
	}
	const unit = 1000.0
	v := float64(b)
	switch {
	case v >= unit*unit*unit*unit:
		return fmt.Sprintf("%.2f TB", v/(unit*unit*unit*unit))
	case v >= unit*unit*unit:
		return fmt.Sprintf("%.1f GB", v/(unit*unit*unit))
	case v >= unit*unit:
		return fmt.Sprintf("%.0f MB", v/(unit*unit))
	case v >= unit:
		return fmt.Sprintf("%.0f KB", v/unit)
	default:
		return fmt.Sprintf("%d B", b)
	}
}

func fmtRateBPS(bps *float64) string {
	if bps == nil || math.IsNaN(*bps) || *bps < 0 {
		return "—"
	}
	v := *bps
	switch {
	case v >= 1024*1024*1024:
		return fmt.Sprintf("%.2f GB/s", v/(1024*1024*1024))
	case v >= 1024*1024:
		return fmt.Sprintf("%.1f MB/s", v/(1024*1024))
	case v >= 1024:
		return fmt.Sprintf("%.0f KB/s", v/1024)
	default:
		return fmt.Sprintf("%.0f B/s", v)
	}
}

func fmtPct(p *float64) string {
	if p == nil || math.IsNaN(*p) {
		return "—"
	}
	return fmt.Sprintf("%.1f%%", *p)
}

func fmtUSD(micros *int64) string {
	if micros == nil {
		return "—"
	}
	v := float64(*micros) / 1e6
	if v < 0.01 && v > 0 {
		return fmt.Sprintf("$%.4f", v)
	}
	return fmt.Sprintf("$%.2f", v)
}

func fmtMoney(micros int64, currency string) string {
	v := float64(micros) / 1e6
	cur := strings.ToUpper(strings.TrimSpace(currency))
	switch cur {
	case "", "USD":
		return fmt.Sprintf("$%.2f", v)
	case "CNY", "RMB":
		return fmt.Sprintf("¥%.2f", v)
	case "EUR":
		return fmt.Sprintf("€%.2f", v)
	default:
		return fmt.Sprintf("%.2f %s", v, cur)
	}
}

func fmtResetUntil(resetMS int64, nowMS int64) string {
	if resetMS <= 0 {
		return ""
	}
	d := time.Duration(resetMS-nowMS) * time.Millisecond
	if d <= 0 {
		return locales.Reset()
	}
	hours := int(d.Hours())
	if hours >= 24 {
		return fmt.Sprintf("%dd %dh", hours/24, hours%24)
	}
	mins := int(d.Minutes()) % 60
	if hours > 0 {
		return fmt.Sprintf("%dh %dm", hours, mins)
	}
	return fmt.Sprintf("%dm", max(mins, 1))
}

func friendlyAgent(agent, source string) string {
	a := strings.ToLower(strings.TrimSpace(agent))
	switch {
	case a == "codex" || strings.Contains(source, "codex"):
		return "Codex"
	case a == "claude" || strings.Contains(source, "claude"):
		return "Claude"
	case a == "opencode" || strings.Contains(source, "opencode"):
		return "OpenCode"
	case a == "qoder-cn" || source == "ai:qoder-cn":
		return "Qoder CN"
	case a == "pi" || source == "ai:pi":
		return "Pi"
	case a == "qoder" || source == "ai:qoder":
		return "Qoder"
	case a == "agy" || source == "ai:agy":
		return "agy"
	case a == "gemini" || strings.Contains(source, "gemini"):
		return "Gemini"
	case agent != "":
		return agent
	default:
		return source
	}
}

func friendlyQuotaTitle(q domain.Quota) string {
	name, window := quotaLabels(q)
	if q.Source == "ai:agy" {
		name = "agy · " + name
	}
	return name + " · " + window
}

func quotaLabels(q domain.Quota) (string, string) {
	name := friendlyAgent("", q.Source)
	if name == "" || name == q.Source {
		name = q.Provider
	}
	scope := q.Scope
	if q.Source == "ai:agy" {
		switch scope {
		case "gemini-weekly":
			return "Gemini", locales.QuotaWeek()
		case "gemini-5h":
			return "Gemini", locales.QuotaShort()
		case "3p-weekly":
			return "Claude & GPT", locales.QuotaWeek()
		case "3p-5h":
			return "Claude & GPT", locales.QuotaShort()
		}
	}
	if scope == "Credits" {
		scope = locales.CreditsLabel()
	}
	switch {
	case scope == "session" && q.Source == "ai:claude":
		scope = locales.QuotaShort()
	case scope == "weekly" || scope == "weekly_all":
		scope = locales.WeeklyLimit()
	case strings.HasSuffix(scope, "m"):
		raw := scope
		if _, after, ok := strings.Cut(raw, ":"); ok {
			raw = after
		}
		var mins int
		if _, err := fmt.Sscanf(raw, "%dm", &mins); err == nil && mins > 0 {
			switch {
			case mins == 10080:
				scope = locales.WeeklyLimit()
			case mins%1440 == 0:
				scope = fmt.Sprintf(locales.DayLimit(), mins/1440)
			case mins%60 == 0:
				scope = fmt.Sprintf(locales.HourLimit(), mins/60)
			default:
				scope = fmt.Sprintf(locales.MinuteLimit(), mins)
			}
		}
	}
	return name, scope
}
