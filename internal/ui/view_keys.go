package ui

import (
	"cmp"
	"fmt"
	"runtime"
	"slices"
	"strings"

	"shihen/internal/domain"
	"shihen/internal/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type keyCap struct {
	Code  int
	Label string
	Flex  float32
	Hand  int // -1 left, 1 right, 0 center/neutral
}

var keyboardRows = keyboardLayout(runtime.GOOS)

// All histories use the same physical position IDs. Only keycaps and the
// modifier row vary between compact ANSI layouts.
func keyboardLayout(platform string) [][]keyCap {
	backspace, caps, enter, shift := "⌫", "⇪", "↩", "⇧"
	bottom := []keyCap{
		{59, "⌃", 1.2, -1}, {58, "⌥", 1.2, -1}, {55, "⌘", 1.5, -1}, {49, "Space", 5.4, 0},
		{54, "⌘", 1.5, 1}, {61, "⌥", 1.2, 1},
	}
	if platform != "darwin" {
		backspace, caps, enter, shift = "Bksp", "Caps", "Enter", "Shift"
		meta := "Super"
		if platform == "windows" {
			meta = "Win"
		}
		bottom = []keyCap{
			{59, "Ctrl", 1.2, -1}, {55, meta, 1.3, -1}, {58, "Alt", 1.2, -1}, {49, "Space", 4.6, 0},
			{61, "Alt", 1.2, 1}, {54, meta, 1.3, 1}, {62, "Ctrl", 1.2, 1},
		}
	}
	return [][]keyCap{
		{
			{50, "`", 1, -1}, {18, "1", 1, -1}, {19, "2", 1, -1}, {20, "3", 1, -1}, {21, "4", 1, -1}, {23, "5", 1, -1},
			{22, "6", 1, 1}, {26, "7", 1, 1}, {28, "8", 1, 1}, {25, "9", 1, 1}, {29, "0", 1, 1}, {27, "-", 1, 1}, {24, "=", 1, 1}, {51, backspace, 1.6, 1},
		},
		{
			{48, "Tab", 1.5, -1}, {12, "Q", 1, -1}, {13, "W", 1, -1}, {14, "E", 1, -1}, {15, "R", 1, -1}, {17, "T", 1, -1},
			{16, "Y", 1, 1}, {32, "U", 1, 1}, {34, "I", 1, 1}, {31, "O", 1, 1}, {35, "P", 1, 1}, {33, "[", 1, 1}, {30, "]", 1, 1}, {42, "\\", 1.1, 1},
		},
		{
			{57, caps, 1.8, -1}, {0, "A", 1, -1}, {1, "S", 1, -1}, {2, "D", 1, -1}, {3, "F", 1, -1}, {5, "G", 1, -1},
			{4, "H", 1, 1}, {38, "J", 1, 1}, {40, "K", 1, 1}, {37, "L", 1, 1}, {41, ";", 1, 1}, {39, "'", 1, 1}, {36, enter, 1.8, 1},
		},
		{
			{56, shift, 2.3, -1}, {6, "Z", 1, -1}, {7, "X", 1, -1}, {8, "C", 1, -1}, {9, "V", 1, -1}, {11, "B", 1, -1},
			{45, "N", 1, 1}, {46, "M", 1, 1}, {43, ",", 1, 1}, {47, ".", 1, 1}, {44, "/", 1, 1}, {60, shift, 2.3, 1},
		},
		append(bottom, keyCap{123, "←", 0.9, 1}, keyCap{126, "↑", 0.9, 1}, keyCap{125, "↓", 0.9, 1}, keyCap{124, "→", 0.9, 1}),
	}
}

var (
	colHeat1         = s.LightDark(s.RGBA(94, 82, 140, 0.16), s.RGBA(161, 151, 219, 0.20))
	colHeat2         = s.LightDark(s.RGBA(94, 82, 140, 0.34), s.RGBA(161, 151, 219, 0.38))
	colHeat3         = s.LightDark(s.RGBA(196, 124, 36, 0.44), s.RGBA(235, 179, 96, 0.48))
	colHeat4         = s.LightDark(s.RGBA(196, 73, 104, 0.62), s.RGBA(234, 122, 150, 0.66))
	colAmberStripBg  = s.LightDark(s.RGBA(196, 124, 36, 0.09), s.RGBA(235, 179, 96, 0.12))
	colAmberBtnBg    = s.LightDark(s.RGBA(196, 124, 36, 0.14), s.RGBA(235, 179, 96, 0.18))
	colAmberBtnHover = s.LightDark(s.RGBA(196, 124, 36, 0.22), s.RGBA(235, 179, 96, 0.28))
)

func viewKeys(st *appState) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(32)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(14)).Children(func() {
				ui.Switch(st.keyboard, locales.MonitorKeys()).OnChange(func() {
					st.toggleKeyboard(st.keyboard.Peek())
				})
				ui.Dynamic(func() {
					snap := st.historyFrame.Get()
					if snap == nil {
						return
					}
					for _, cs := range snap.Status {
						if cs.Source == "key_stats" && cs.State == domain.Active {
							ui.Text(locales.TrackingKeys()).Style(stSubtle, s.SingleLine(true))
							return
						}
					}
				})
				ui.Spacer()
				rangePicker(st)
			})

			// Wrapped amber notice strip when permission is missing or collector errored.
			ui.Dynamic(func() {
				snap := st.historyFrame.Get()
				if snap == nil {
					return
				}
				for _, cs := range snap.Status {
					if cs.Source != "key_stats" {
						continue
					}
					if cs.State != domain.NeedsPermission && cs.State != domain.Unsupported && cs.State != domain.Error {
						return
					}
					msg := keyboardPermissionAction(cs.Permission)
					if msg == "" {
						msg = strings.TrimSpace(cs.Detail)
					}
					if msg == "" {
						switch cs.State {
						case domain.NeedsPermission:
							msg = locales.InputAccessHint()
						case domain.Unsupported:
							msg = locales.KeyboardUnsupported()
						default:
							msg = locales.KeyboardError()
						}
					}
					ui.Row().Style(
						s.Width(s.Fill),
						s.Padding(10, 14),
						s.Radius(10),
						s.Background(colAmberStripBg),
						s.Align(s.Center),
						s.Gap(14),
					).Children(func() {
						ui.Box().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
							ui.Text(msg).Style(s.FontSize(12), s.TextColor(colAmber), s.LineHeight(1.45))
						})
						if cs.State == domain.NeedsPermission && cs.Permission == domain.InputMonitoring {
							ui.Text(locales.OpenSettings()).Style(
								stRangeTab,
								s.TextColor(colAmber),
								s.FontWeight(s.Semibold),
								s.Background(colAmberBtnBg),
								s.Hover(s.Background(colAmberBtnHover)),
								s.NoShrink(true),
								s.NoWrap(true),
							).Label(locales.OpenSettings()).OnClick(func() {
								st.openPermission(PermInputMonitoring)
							})
						}
					})
					return
				}
			})
		})

		metricRow(func() {
			kpi(locales.Keystrokes(), func() string {
				snap := st.historyFrame.Get()
				if snap == nil || snap.History == nil || (snap.History.Keys.ObservedMS == 0 && snap.History.Keys.Total == 0) {
					return "—"
				}
				return fmtCount(snap.History.Keys.Total)
			}, nil)

			kpi(locales.Speed(), func() string {
				snap := st.historyFrame.Get()
				if snap == nil || snap.History == nil || snap.History.Keys.KPM == nil {
					return "—"
				}
				return fmt.Sprintf("%.0f", *snap.History.Keys.KPM)
			}, nil)

			kpi(locales.TypingSpeed(), func() string {
				snap := st.historyFrame.Get()
				if snap == nil || snap.History == nil || snap.History.Keys.KPM == nil {
					return "—"
				}
				return fmt.Sprintf("%.0f WPM", *snap.History.Keys.KPM/5.0)
			}, nil)

			kpi(locales.CorrectionRate(), func() string {
				snap := st.historyFrame.Get()
				if snap == nil || snap.History == nil {
					return "—"
				}
				c := snap.History.Keys.Counts
				typed := c.Alpha + c.Digit + c.Space + c.Backspace
				if typed <= 0 {
					return "—"
				}
				return fmt.Sprintf("%.1f%%", float64(c.Backspace)*100/float64(typed))
			}, nil)
		})

		keyDetails(st)
		keyCadence(st)
	})
}

func keyDetails(st *appState) {
	// Keyboard heatmap section with compact 5-dot scale legend.
	ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Wrap(true), s.Justify(s.SpaceBetween), s.Gap(12)).Children(func() {
			ui.Row().Style(s.Gap(12), s.Align(s.Center)).Children(func() {
				ui.Text(locales.Heatmap()).Style(stSecTitle)
				renderHeatmapLegend()
			})
			ui.Text(func() string {
				snap := st.historyFrame.Get()
				if snap == nil || snap.History == nil || len(snap.History.Keys.KeyCodes) == 0 {
					if snap != nil && !snap.KeyboardEnabled {
						return locales.EnableHeatmap()
					}
					return locales.NoKeystrokes()
				}
				return formatHeatmapSummary(snap.History.Keys.KeyCodes)
			}).Style(stNumMuted)
		})
		ui.Dynamic(func() {
			var codes map[int]int64
			if snap := st.historyFrame.Get(); snap != nil && snap.History != nil {
				codes = snap.History.Keys.KeyCodes
			}
			if len(codes) > 0 || keyboardHeatmapActive(st) {
				renderKeyboardHeatmap(codes)
			}
		})
	})

	// Top shortcuts & category breakdown.
	ui.Box().Style(sectionGrid(48)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(14)).Children(func() {
			sectionHeader(locales.Shortcuts(), func() {
				ui.Text(func() string {
					snap := st.historyFrame.Get()
					if snap == nil || snap.History == nil || snap.History.Keys.Total == 0 {
						return ""
					}
					sc := snap.History.Keys.Counts.Shortcut
					pct := float64(sc) * 100 / float64(snap.History.Keys.Total)
					return fmt.Sprintf(locales.ShortcutShare(), fmtCount(sc), pct)
				}).Style(stNumMuted)
			})
			ui.Dynamic(func() {
				snap := st.historyFrame.Get()
				if snap == nil || snap.History == nil {
					ui.Text(locales.WaitingForData()).Style(stSubtle)
					return
				}
				combos := effectiveCombos(snap.History.Keys)
				if len(combos) == 0 {
					if !snap.KeyboardEnabled {
						ui.Text(locales.EnableShortcuts()).Style(stSubtle)
					} else {
						ui.Text(locales.NoShortcuts()).Style(stSubtle)
					}
					return
				}
				if len(combos) > 10 {
					combos = combos[:10]
				}
				maxHits := max(combos[0].Hits, 1)
				width := float32(68)
				if runtime.GOOS != "darwin" {
					width = 136
				}
				cols := s.Columns(s.Tracks(s.Fixed(width), s.Fr(1), s.Fixed(56)))
				ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
					for _, item := range combos {
						pct := float64(item.Hits) * 100 / float64(maxHits)
						ui.Box().Style(s.Width(s.Fill), cols, s.Gap(10), s.Align(s.Center)).Children(func() {
							ui.Text(item.Combo).Style(stBody, s.FontWeight(s.Semibold), s.SingleLine(true)).Tooltip(item.Combo)
							slimBar(pct, colRose, 5)
							ui.Text(fmtCount(item.Hits)).Style(stNumMuted, s.TextAlign(s.End))
						})
					}
				})
			})
		})

		ui.Column().Style(s.Width(s.Fill), s.Gap(14)).Children(func() {
			sectionHeader(locales.KeyGroups(), func() {
				ui.Text(func() string {
					snap := st.historyFrame.Get()
					if snap == nil || snap.History == nil || (snap.History.Keys.ActiveMinutes == 0 && snap.History.Keys.Total == 0) {
						return ""
					}
					return fmt.Sprintf(locales.ActiveMinutes(), snap.History.Keys.ActiveMinutes)
				}).Style(stNumMuted)
			})
			ui.Dynamic(func() {
				snap := st.historyFrame.Get()
				if snap == nil || snap.History == nil || snap.History.Keys.Total == 0 {
					if snap != nil && !snap.KeyboardEnabled {
						ui.Text(locales.EnableGroups()).Style(stSubtle)
					} else {
						ui.Text(locales.NoKeys()).Style(stSubtle)
					}
					return
				}
				c := snap.History.Keys.Counts
				tot := float64(max(snap.History.Keys.Total, 1))
				type catRow struct {
					Name string
					Val  int64
					Col  s.Color
				}
				rows := []catRow{
					{locales.Letters(), c.Alpha, colAccent},
					{locales.Space(), c.Space, colCyan},
					{locales.Modifiers(), c.Modifier, colTeal},
					{locales.Backspace(), c.Backspace, colAmber},
					{locales.Shortcut(), c.Shortcut, colRose},
					{locales.Enter(), c.Enter, colAccent},
					{locales.Numbers(), c.Digit, colCyan},
					{locales.Arrows(), c.Arrow, colTeal},
					{locales.Other(), c.Other, colMuted},
				}
				slices.SortFunc(rows, func(a, b catRow) int {
					return cmp.Or(cmp.Compare(b.Val, a.Val), cmp.Compare(a.Name, b.Name))
				})
				cols := s.Columns(s.Tracks(s.Fixed(74), s.Fr(1), s.Fixed(84)))
				ui.Column().Style(s.Width(s.Fill), s.Gap(9)).Children(func() {
					for _, r := range rows {
						pct := float64(r.Val) * 100 / tot
						ui.Box().Style(s.Width(s.Fill), cols, s.Gap(12), s.Align(s.Center)).Children(func() {
							ui.Text(r.Name).Style(stBody, s.NoWrap(true))
							slimBar(pct, r.Col, 5)
							ui.Text(fmt.Sprintf("%s · %.0f%%", fmtCount(r.Val), pct)).Style(stNumMuted, s.TextAlign(s.End))
						})
					}
				})
			})
		})
	})

}

func keyCadence(st *appState) {
	// Hourly/Daily typing cadence bar chart.
	ui.Column().Style(s.Width(s.Fill), s.Gap(14)).Children(func() {
		sectionHeader(locales.TimeDistribution(), func() {
			ui.Text(func() string {
				snap := st.historyFrame.Get()
				if snap == nil || snap.History == nil {
					return ""
				}
				var peak int64
				for _, b := range snap.History.Hours {
					if b.Keys.Total > peak {
						peak = b.Keys.Total
					}
				}
				if peak == 0 {
					return ""
				}
				return fmt.Sprintf(locales.HourlyPeak(), fmtCount(peak))
			}).Style(stNumMuted)
		})
		ui.Dynamic(func() {
			snap := st.historyFrame.Get()
			if snap == nil || snap.History == nil {
				bucketBarChart(locales.KeyTrend(), 122, nil, colTeal)
				return
			}
			h := snap.History
			useDays := h.Window.ToMS-h.Window.FromMS > 36*3600_000 && len(h.Days) > 0
			src := h.Hours
			if useDays {
				src = h.Days
			}
			bars := make([]barDatum, 0, len(src))
			for _, b := range src {
				lbl := formatAxisHour(b.StartMS, useDays)
				tip := fmt.Sprintf(locales.KeyTip(), lbl, fmtCount(b.Keys.Total))
				if b.Keys.KPM != nil {
					tip = fmt.Sprintf(locales.KeySpeedTip(), lbl, fmtCount(b.Keys.Total), *b.Keys.KPM)
				}
				bars = append(bars, barDatum{
					Label:   lbl,
					Value:   float64(b.Keys.Total),
					HasData: b.Keys.ObservedMS > 0,
					Tip:     tip,
				})
			}
			bucketBarChart(locales.KeyTrend(), 122, bars, colTeal)
		})
	})
}

func renderHeatmapLegend() {
	steps := []s.Color{colTrack, colHeat1, colHeat2, colHeat3, colHeat4}
	ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
		ui.Text(locales.Low()).Style(stSubtle, s.NoWrap(true))
		for _, col := range steps {
			ui.Box().Style(s.Width(8), s.Height(8), s.Radius(2), s.Background(col))
		}
		ui.Text(locales.High()).Style(stSubtle, s.NoWrap(true))
	})
}

func keyboardHeatmapActive(st *appState) bool {
	snap := st.historyFrame.Get()
	if snap == nil || !snap.KeyboardEnabled || st.recording.Get().KeyCodesOff {
		return false
	}
	for _, cs := range snap.Status {
		if cs.Source == "key_stats" && cs.State == domain.Active {
			return true
		}
	}
	return false
}

func renderKeyboardHeatmap(codes map[int]int64) {
	var maxHits, totalHits int64
	for _, row := range keyboardRows {
		for _, k := range row {
			h := codes[k.Code]
			totalHits += h
			if h > maxHits {
				maxHits = h
			}
		}
	}

	ui.Column().Style(s.Width(s.Fill), s.Gap(5)).Children(func() {
		for _, row := range keyboardRows {
			ui.Row().Style(s.Width(s.Fill), s.Gap(5)).Children(func() {
				for _, k := range row {
					hits := codes[k.Code]
					bg := heatColor(hits, maxHits)
					txtCol := colMuted
					if hits > 0 {
						txtCol = colInk
					}
					tip := fmt.Sprintf(locales.UnusedKey(), k.Label)
					if hits > 0 && totalHits > 0 {
						tip = fmt.Sprintf(locales.KeyShare(), k.Label, fmtCount(hits), float64(hits)*100/float64(totalHits))
					}
					ui.Box().Style(
						s.Grow(k.Flex),
						s.MinWidth(0),
						s.Height(34),
						s.Radius(7),
						s.Background(bg),
						s.Align(s.Center),
						s.Justify(s.Center),
					).Tooltip(tip).Children(func() {
						ui.Text(k.Label).Style(s.FontSize(11), s.FontWeight(s.Medium), s.TextColor(txtCol), s.NoWrap(true))
					})
				}
			})
		}
	})
}

func heatColor(hits, maxHits int64) s.Color {
	if hits <= 0 || maxHits <= 0 {
		return colTrack
	}
	ratio := float64(hits) / float64(maxHits)
	switch {
	case ratio > 0.72:
		return colHeat4
	case ratio > 0.42:
		return colHeat3
	case ratio > 0.16:
		return colHeat2
	default:
		return colHeat1
	}
}

func formatHeatmapSummary(codes map[int]int64) string {
	var left, right int64
	type topK struct {
		lbl  string
		hits int64
	}
	var tops []topK
	for _, row := range keyboardRows {
		for _, k := range row {
			h := codes[k.Code]
			if h <= 0 {
				continue
			}
			if k.Hand < 0 {
				left += h
			} else if k.Hand > 0 {
				right += h
			}
			tops = append(tops, topK{k.Label, h})
		}
	}
	slices.SortFunc(tops, func(a, b topK) int {
		return cmp.Or(cmp.Compare(b.hits, a.hits), cmp.Compare(a.lbl, b.lbl))
	})
	var parts []string
	if left+right > 0 {
		lPct := float64(left) * 100 / float64(left+right)
		parts = append(parts, fmt.Sprintf(locales.HandShare(), lPct, 100-lPct))
	}
	if len(tops) > 0 {
		var names []string
		for i := 0; i < len(tops) && i < 3; i++ {
			names = append(names, tops[i].lbl)
		}
		parts = append(parts, locales.Frequent(strings.Join(names, " ")))
	}
	if len(parts) == 0 {
		return ""
	}
	return strings.Join(parts, "   ")
}

func effectiveCombos(k domain.Keyboard) []domain.KeyCombo {
	if len(k.Combos) > 0 {
		return k.Combos
	}
	// Older records stored just the six primary-modifier shortcuts.
	prefix := "Ctrl+"
	if runtime.GOOS == "darwin" {
		prefix = "⌘"
	}
	var out []domain.KeyCombo
	for i, lbl := range domain.ChordLabels {
		if k.Chords[i] > 0 {
			out = append(out, domain.KeyCombo{Combo: prefix + lbl, Hits: k.Chords[i]})
		}
	}
	slices.SortFunc(out, func(a, b domain.KeyCombo) int {
		return cmp.Or(cmp.Compare(b.Hits, a.Hits), cmp.Compare(a.Combo, b.Combo))
	})
	return out
}
