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

// Palette tokens are resolved by each window when it paints, including charts.
var (
	colCanvas   = s.Palette.Background
	colInk      = s.Palette.Text
	colMuted    = s.Palette.TextMuted
	colSubtle   = colMuted.Alpha(.76)
	colAccent   = s.Palette.Accent
	colTeal     = s.Palette.Success
	colAmber    = s.Palette.Warning
	amberLight  = s.Hex("#c47c24")
	amberDark   = s.Hex("#ebb360")
	colRose     = s.Palette.Danger
	colCyan     = s.Palette.Focus
	colHover    = colInk.Alpha(.065)
	colActiveBg = colAccent.Alpha(.13)
	colTrack    = colInk.Alpha(.085)
	colBarIdle  = colInk.Alpha(.16)

	colDangerBg = colRose.Alpha(.12)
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
	stMenuTrigger = s.Of(stInlineLink, s.Align(s.Center), s.Gap(6), s.Padding(6, 8))
	stBackLink    = s.Of(stInlineLink, s.Align(s.Center), s.Gap(4), s.Padding(6, 8), s.Margin(0, 0, 0, -8), s.TextColor(colAccent))
	stActionBtn   = s.Of(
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

func chevronIcon(path string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg viewBox="0 0 12 12" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"><path d="` + path + `"/></svg>`))
}

var (
	icoCalendar     = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round"><rect x="2" y="3.5" width="12" height="10.75" rx="2"/><path d="M5 1.75v3M11 1.75v3M2 7h12"/></svg>`))
	icoFilter       = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round"><path d="M1.75 4h12.5M4 8h8M6.5 12h3"/></svg>`))
	stPickerIcon    = s.Of(s.Width(14), s.Height(14), s.NoShrink(true), s.AlignSelf(s.Center))
	icoChevronDown  = chevronIcon("M2 4L6 8L10 4")
	icoChevronUp    = chevronIcon("M2 8L6 4L10 8")
	icoChevronLeft  = chevronIcon("M8 2L4 6L8 10")
	icoChevronRight = chevronIcon("M4 2L8 6L4 10")
	stChevron       = s.Of(s.Width(12), s.Height(12), s.NoShrink(true), s.AlignSelf(s.Center))

	icoSidebar  = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.35" stroke-linecap="round" stroke-linejoin="round"><rect x="1.75" y="2.75" width="12.5" height="10.5" rx="2"/><path d="M5.75 2.75v10.5"/></svg>`))
	icoApps     = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round"><rect x="2" y="3" width="12" height="10" rx="1.8"/><path d="M2 6h12"/></svg>`))
	icoKeys     = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round"><rect x="1.5" y="3.5" width="13" height="9" rx="1.8"/><path d="M4.2 6.5h1M7.5 6.5h1M10.8 6.5h1.2M4.5 9.5h7"/></svg>`))
	icoSystem   = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round"><path d="M1.5 8.5h3l1.7-4.5 2.6 8 1.7-3.5h4"/></svg>`))
	icoAI       = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round"><path d="M8 1.8l1.5 4.2 4.2 1.5-4.2 1.5L8 13.2 6.5 9 2.3 7.5 6.5 6z"/></svg>`))
	icoSettings = ui.MustParseSVG([]byte(`<svg viewBox="0 0 20 20" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linejoin="round">
	<path d="M8.6 2h2.8l.5 1.9 1.1.46 1.7-1 1.94 1.94-1 1.7.46 1.1 1.9.5v2.8l-1.9.5-.46 1.1 1 1.7-1.94 1.94-1.7-1-1.1.46-.5 1.9H8.6l-.5-1.9-1.1-.46-1.7 1-1.94-1.94 1-1.7-.46-1.1-1.9-.5V8.6l1.9-.5.46-1.1-1-1.7L5.3 3.36l1.7 1 1.1-.46Z"/>
	<circle cx="10" cy="10" r="3.1"/></svg>`))
)

func toolbarIconButton(icon *ui.SVG) ui.Element {
	return ui.Box().Style(stIconBtn, s.Width(28), s.Height(26)).Children(func() {
		ui.Icon(icon).Style(s.Width(17), s.Height(17))
	})
}

// DesktopPalette is a snapshot of the desktop's hex colors.
type DesktopPalette struct {
	Background, Foreground, Accent string
	Muted, Selection               string
	Red, Green, Yellow, Cyan       string
	Dark                           bool
}

var desktopPalette = ui.NewSignal(DesktopPalette{})

// SetDesktopPalette runs on the UI thread. Pass nil for Shihen's light/dark pair.
func SetDesktopPalette(p *DesktopPalette) {
	if p == nil {
		desktopPalette.Set(DesktopPalette{})
		return
	}
	desktopPalette.Set(*p)
}

func bindTheme(c *ui.Context) {
	light, dark := makeThemes()
	ui.Watch(desktopPalette.Get, func(p, _ DesktopPalette) {
		if p.Background == "" {
			c.SetThemes(light, dark)
			return
		}
		base := light
		if p.Dark {
			base = dark
		}
		c.SetTheme(p.theme(base))
	})
}

func (p DesktopPalette) theme(base *ui.Theme) *ui.Theme {
	color := func(hex string, def s.Color) s.Color {
		if v, err := s.ParseHex(hex); err == nil {
			return v
		}
		return def
	}
	t := base.WithAccent(color(p.Accent, base.Accent))
	t.Background = color(p.Background, base.Background)
	t.Text = color(p.Foreground, base.Text)
	// Some Omarchy themes use muted for separators, too faint for labels.
	t.TextMuted = color(p.Muted, t.Background.Mix(t.Text, .78))
	if textContrast(t.TextMuted, t.Background) < 4.5 {
		t.TextMuted = t.Background.Mix(t.Text, .78)
	}
	t.Surface = t.Background.Mix(t.Text, .045)
	t.SurfaceHover = t.Background.Mix(t.Text, .09)
	t.SurfacePressed = t.Surface.Mix(t.Accent, .16)
	t.Border = t.Text.Alpha(.12)
	t.Scrollbar = t.Text.Alpha(.35)
	t.InactiveAccent = t.TextMuted
	t.Selection = color(p.Selection, t.Selection)
	t.Danger = color(p.Red, base.Danger)
	t.Success = color(p.Green, base.Success)
	t.Warning = color(p.Yellow, base.Warning)
	t.Focus = color(p.Cyan, base.Focus)
	return t
}

func textContrast(a, b s.Color) float64 {
	linear := func(v uint8) float64 {
		x := float64(v) / 255
		if x <= .04045 {
			return x / 12.92
		}
		return math.Pow((x+.055)/1.055, 2.4)
	}
	luminance := func(c s.Color) float64 {
		return .2126*linear(c.R) + .7152*linear(c.G) + .0722*linear(c.B)
	}
	x, y := luminance(a), luminance(b)
	return (max(x, y) + .05) / (min(x, y) + .05)
}

func makeThemes() (*ui.Theme, *ui.Theme) {
	light := *ui.LightTheme()
	light.Background = s.Hex("#faf7f5")
	light.Surface = s.Hex("#fffdfc")
	light.SurfacePressed = s.Hex("#ffffff")
	light.SurfaceHover = s.Hex("#eae5e1")
	light.Border = s.RGBA(56, 48, 74, 0.08)
	light.Text = s.Hex("#322c42")
	light.TextMuted = s.Hex("#7b748c")
	light.Accent = s.Hex("#5e528c")
	light.AccentHover = s.Hex("#4d4375")
	light.AccentPressed = s.Hex("#3f3661")
	light.Danger = s.Hex("#c44968")
	light.Warning = amberLight
	light.Success = s.Hex("#2a8c7a")
	light.Focus = s.Hex("#3a83a8")
	light.Radius = 10
	light.Spacing = 4
	light.FontSize = 13

	dark := *ui.DarkTheme()
	dark.Background = s.Hex("#141319")
	dark.Surface = s.Hex("#201e27")
	dark.SurfacePressed = s.Hex("#413b53")
	dark.SurfaceHover = s.Hex("#25232e")
	dark.Border = s.RGBA(255, 255, 255, 0.08)
	dark.Text = s.Hex("#efecf6")
	dark.TextMuted = s.Hex("#938da3")
	dark.Accent = s.Hex("#a197db")
	dark.AccentHover = s.Hex("#8e83cc")
	dark.AccentPressed = s.Hex("#796dbb")
	dark.AccentText = dark.Surface
	dark.Danger = s.Hex("#ea7a96")
	dark.Warning = amberDark
	dark.Success = s.Hex("#4ec7b0")
	dark.Focus = s.Hex("#64b6e0")
	dark.Radius = 10
	dark.Spacing = 4
	dark.FontSize = 13
	return &light, &dark
}

func pageLayout() s.Attr {
	return s.Of(s.Width(s.Fill), s.Gap(24), s.When(narrowWindow(), s.Gap(16)))
}

func navigationTabs(compact func() bool) ui.Element {
	return ui.Row().Style(s.Gap(24), s.When(compact, s.Gap(14)), s.Align(s.Center), s.Wrap(true))
}

func navigationTab(label string, compact, selected func() bool, click func()) {
	ui.Text(label).Style(
		stMicroLabel, s.FontSize(13), s.Padding(7, 0), s.Cursor(s.CursorPointer), s.Hover(s.TextColor(colAccent)),
		s.When(compact, s.FontSize(12)),
		s.BorderWidth(0, 0, 2, 0), s.BorderColor(colAccent.Alpha(0)),
		s.When(selected, s.TextColor(colInk), s.FontWeight(s.Semibold), s.BorderColor(colAccent)),
	).Role(ui.RoleButton).Focusable().Label(label).OnClick(click)
}

func pageTabs[T comparable](active *ui.Signal[T], options ...choice[T]) ui.Element {
	return ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
		for _, tab := range options {
			ui.Text(tab.label).Style(stRangeTab, s.When(func() bool { return active.Get() == tab.value }, stRangeTabActive)).Role(ui.RoleButton).Focusable().Label(tab.label).OnClick(func() { active.Set(tab.value) })
		}
	})
}

func sectionHeader(title string, right func()) ui.Element {
	return ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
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

func (st *appState) section() ui.Element { return st.shoot.target(ui.Column()) }

func (st *appState) metricRow(cells func()) {
	st.shoot.target(ui.Box()).Style(
		s.Width(s.Fill),
		s.Margin(0, -10, 0, -10),
		metricGrid(),
	).Children(cells)
}

func (st *appState) kpi(label string, value func() string, onClick func()) ui.Element {
	cell := st.section().Style(s.Width(s.Fill), s.Padding(8, 10), s.Gap(6))
	if onClick != nil {
		hover := ui.NewSignal(false)
		return cell.Style(s.Cursor(s.CursorPointer)).OnHover(hover.Set).OnClick(onClick).Children(func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(6), s.TextColor(colMuted), s.When(hover.Get, s.TextColor(colAccent))).Children(func() {
				ui.Text(label).Style(s.FontSize(12), s.FontWeight(s.Medium), s.NoWrap(true))
				ui.Icon(icoJump).Style(stChevron)
			})
			ui.Text(value).Style(stKPIVal, s.When(narrowWindow(), s.FontSize(21)), s.When(hover.Get, s.TextColor(colAccent)))
		})
	}
	return cell.Children(func() {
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

func fmtBinarySize(bytes int64) string {
	switch {
	case bytes < 0:
		return "—"
	case bytes >= 1<<30:
		return fmt.Sprintf("%.2f GiB", float64(bytes)/(1<<30))
	case bytes >= 1<<20:
		return fmt.Sprintf("%.1f MiB", float64(bytes)/(1<<20))
	case bytes >= 1<<10:
		return fmt.Sprintf("%.0f KiB", float64(bytes)/(1<<10))
	default:
		return fmt.Sprintf("%d B", bytes)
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
		return "Antigravity"
	case a == "devin" || source == "ai:devin":
		return "Devin"
	case a == "gemini":
		return "Gemini"
	case a == "copilot":
		return "Copilot CLI"
	case a == "kimi":
		return "Kimi Code"
	case a == "hermes":
		return "Hermes"
	case a == "omp":
		return "Oh My Pi"
	case a == "qwen":
		return "Qwen Code"
	case a == "kilo":
		return "Kilo Code"
	case a == "amp":
		return "Amp"
	case a == "cline":
		return "Cline"
	case agent != "":
		return agent
	default:
		return source
	}
}

func friendlyQuotaTitle(q domain.Quota) string {
	name, window := quotaLabels(q)
	if q.Source == "ai:agy" {
		name = friendlyAgent("", q.Source) + " · " + name
	}
	return name + " · " + window
}

func weeklyQuota(scope string) bool {
	switch scope {
	case "weekly", "weekly_all", "7d", "gemini-weekly", "3p-weekly", "10080m":
		return true
	}
	return strings.HasSuffix(scope, ":10080m")
}

func quotaLabels(q domain.Quota) (string, string) {
	name := friendlyAgent("", q.Source)
	if name == "" || name == q.Source {
		name = q.Provider
	}
	scope := q.Scope
	if q.Source == "ai:codex" {
		if pool, _, ok := strings.Cut(scope, ":"); ok && pool != "codex" && pool != "default" {
			name += " · " + strings.TrimPrefix(pool, "codex_")
		}
	}
	if q.Source == "ai:agy" {
		switch scope {
		case "gemini-weekly", "gemini-5h":
			name = "Gemini"
		case "3p-weekly", "3p-5h":
			name = "Claude & GPT"
		}
	}
	switch {
	case scope == "Credits":
		scope = locales.CreditsLabel()
	case scope == "session" && q.Source == "ai:claude", scope == "gemini-5h", scope == "3p-5h", strings.HasSuffix(scope, ":300m"):
		scope = locales.QuotaShort()
	case weeklyQuota(scope):
		scope = locales.QuotaWeek()
	case strings.HasSuffix(scope, "m"):
		raw := scope
		if _, after, ok := strings.Cut(raw, ":"); ok {
			raw = after
		}
		var mins int
		if _, err := fmt.Sscanf(raw, "%dm", &mins); err == nil && mins > 0 {
			switch {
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
