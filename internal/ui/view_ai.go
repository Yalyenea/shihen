package ui

import (
	"cmp"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
	"time"

	"shihen/internal/domain"
	"shihen/internal/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type aiAggregate struct {
	rows                                     []domain.AITotal
	quotas                                   []domain.Quota
	input, cached, writes, output, reasoning int64
	requests, sessions, daily                int64
	counted, partialRequests                 bool
}

func number[T int64 | float64](p *T) T {
	if p == nil {
		return 0
	}
	return *p
}

func summarizeAI(h *domain.History, agent string) aiAggregate {
	var a aiAggregate
	for _, q := range h.Quotas {
		if agent == "all" || q.Source == "ai:"+agent {
			a.quotas = append(a.quotas, q)
		}
	}
	for id, n := range h.AISessions {
		if agent == "all" || id == agent {
			a.sessions += n
		}
	}
	for _, r := range h.AI {
		if agent != "all" && agent != r.Agent {
			continue
		}
		a.rows = append(a.rows, r)
		a.daily += r.DailyTokens
		a.input += number(r.InputTokens)
		a.cached += number(r.CachedTokens)
		a.writes += number(r.CacheWriteTokens)
		a.output += number(r.OutputTokens)
		a.reasoning += number(r.ReasoningTokens)
		a.requests += number(r.Requests)
		a.counted = a.counted || r.Requests != nil
		a.partialRequests = a.partialRequests || r.PartialRequests
	}
	return a
}

func requestCount(n int64, partial bool) string {
	value := fmtCount(n)
	if partial {
		value += "+"
	}
	return value
}

func (a aiAggregate) volume() string {
	return fmtCount(a.input + a.output + a.daily)
}

const (
	aiUsage     = "usage"
	aiAccounts  = "accounts"
	aiResources = "resources"
)

func viewAI(st *appState) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
		compact := narrowWindow()
		tabs := ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(8), s.Wrap(true)).Children(func() {
			navigationTabs(compact).Children(func() {
				for _, tab := range []choice[string]{{aiUsage, locales.AiUsageTab()}, {aiAccounts, locales.AiAccountsTab()}, {aiResources, locales.AgentResources()}} {
					navigationTab(tab.label, compact, func() bool { return st.aiTab.Get() == tab.value }, func() { st.aiTab.Set(tab.value) })
				}
			})
			ui.Show(func() bool {
				return st.aiTab.Get() == aiUsage || st.aiTab.Get() == aiResources && st.agentMode.Get() == agentRecords
			}, func() { rangePicker(st.rangeState) })
		})
		ui.DynamicOn(st.aiTab.Get, func(tab string) {
			switch tab {
			case aiAccounts:
				st.pageToolbar(tabs)
				viewAccounts(st)
			case aiResources:
				viewAgentResources(st)
			default:
				viewAgentUsage(st)
			}
		})
	})
}

func viewAgentUsage(st *appState) {
	sortCol, desc := ui.NewSignal("tokens"), ui.NewSignal(true)
	quotaSelection := ui.NewSignal(quotaTrack{})
	barsMode := ui.NewSignal(false)
	showCache := ui.NewSignal(false)
	ui.Column().Style(pageLayout()).Children(func() {
		if st.host.SetAI != nil && len(st.host.AIAgents) > 0 && len(st.aiSettings.EnabledAgents) == 0 {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Text(locales.AiChooseAgents()).Style(stInlineLink, s.TextColor(colAccent)).OnClick(func() {
					st.openSettings(settingsTools)
				})
			})
		}
		st.pageToolbar(ui.Column().Style(s.Width(s.Fill))).Children(func() {
			ui.Dynamic(func() {
				ids := map[string]bool{}
				for _, day := range st.activityDays.Get() {
					for agent := range day.TokensByAgent {
						ids[agent] = true
					}
				}
				active := st.aiAgent.Get()
				if active != "all" {
					ids[active] = true
				}
				if snap := st.historyFrame.Get(); snap != nil && snap.History != nil {
					for _, r := range snap.History.AI {
						ids[r.Agent] = true
					}
					for _, slot := range trendSlots(snap.History) {
						for _, q := range slot.QuotaPoints {
							ids[strings.TrimPrefix(q.Source, "ai:")] = true
						}
					}
					for _, q := range snap.History.Quotas {
						ids[strings.TrimPrefix(q.Source, "ai:")] = true
					}
				}
				ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Start)).Children(func() {
					ui.Row().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(4), s.Wrap(true)).Children(func() {
						for _, id := range append([]string{"all"}, slices.Sorted(maps.Keys(ids))...) {
							name := friendlyAgent(id, "")
							label := locales.SourceLabel(name)
							if id == "all" {
								name, label = locales.All(), locales.AllSources()
							}
							ui.Text(name).Style(stRangeTab, s.When(func() bool { return active == id }, stRangeTabActive)).Role(ui.RoleButton).Focusable().Label(label).OnClick(func() { st.aiAgent.Set(id) })
						}
					})
					quotaRefreshButton(st.snap, st.aiAgent.Get, st.host.RefreshQuotas, false)
				})
			})
		})
		ui.Dynamic(func() {
			id := st.aiAgent.Get()
			if id == "all" {
				return
			}
			var linked []domain.AccountView
			for _, v := range st.accountViews.Get() {
				if slices.Contains(strings.Fields(v.LocalAgents), id) {
					linked = append(linked, v)
				}
			}
			if len(linked) == 0 {
				return
			}
			ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Align(s.Center), s.Gap(6)).Children(func() {
				ui.Text(locales.AcctLinkedAccounts()).Style(stMicroLabel)
				for _, v := range linked {
					ui.Text(v.Name).Style(stInlineLink, s.TextColor(colAccent)).OnClick(func() { st.revealAccountID = v.ID; st.aiTab.Set(aiAccounts) })
				}
			})
		})
		summary := ui.NewMemo(func() *aiAggregate {
			snap := st.historyFrame.Get()
			if snap == nil || snap.History == nil {
				return nil
			}
			a := summarizeAI(snap.History, st.aiAgent.Get())
			return &a
		})
		ui.Dynamic(func() {
			a := summary.Get()
			if a == nil {
				return
			}
			if len(a.rows) > 0 {
				st.aiMetrics(*a)
			}
			if len(a.quotas) > 0 {
				st.quotaRings(a.quotas)
			}
		})
		ui.Dynamic(func() {
			if snap := st.historyFrame.Get(); snap != nil && snap.History != nil {
				st.quotaTrend(snap.History, st.aiAgent.Get(), quotaSelection)
			}
		})
		detailActivity(st, domain.AIMonitor, locales.ActivityTokens())
		ui.Dynamic(func() {
			snap := st.historyFrame.Get()
			if snap == nil || snap.History == nil {
				return
			}
			agent := st.aiAgent.Get()
			a := summary.Get()
			if len(a.rows) == 0 {
				if agent == "all" {
					ui.Text(locales.NoAIForPeriod()).Style(stMuted)
				} else {
					ui.Text(fmt.Sprintf(locales.NoAgentForPeriod(), friendlyAgent(agent, ""))).Style(stMuted)
				}
				return
			}
			aiTrend(st, snap.History, agent, *a, barsMode, showCache)
			ui.Dynamic(func() { st.aiModels(a.rows, sortCol, desc) })
		})
	})
}

func (st *appState) aiMetrics(a aiAggregate) {
	st.shoot.target(ui.Box()).Style(s.Width(s.Fill), s.Columns(s.Repeat(3, s.Fr(1))), s.Gap(16), s.When(narrowWindow(), s.Gap(8))).Children(func() {
		metric := func(name, value, detail, tip string) {
			st.section().Style(s.Gap(6)).Tooltip(tip).Children(func() {
				ui.Text(name).Style(stMicroLabel)
				ui.Text(value).Style(stKPIVal, s.When(narrowWindow(), s.FontSize(21)))
				if detail != "" {
					ui.Text(detail).Style(stMuted)
				}
			})
		}
		tokens := a.input + a.output + a.daily
		if tokens > 0 {
			tip := fmt.Sprintf("%s %d", locales.TotalTokens(), tokens)
			if a.input+a.output > 0 {
				tip += fmt.Sprintf("\n%s %s · %s %s", locales.FreshInput(), fmtCount(a.input-a.cached-a.writes), locales.Output(), fmtCount(a.output))
			}
			if a.writes > 0 {
				tip += "\n" + locales.CacheWrite() + " " + fmt.Sprint(a.writes)
			}
			if a.reasoning > 0 {
				tip += "\n" + fmt.Sprintf(locales.ReasoningOutput(), fmt.Sprint(a.reasoning))
			}
			metric(locales.TotalTokens(), a.volume(), locales.NoCacheReads()+" "+fmtCount(tokens-a.cached), tip)
			hit, reads, readTip := "—", "", ""
			if a.input > 0 {
				hit = fmt.Sprintf("%.1f%%", 100*float64(a.cached)/float64(a.input))
				reads = locales.CacheRead() + " " + fmtCount(a.cached)
				readTip = locales.CacheRead() + " " + fmt.Sprint(a.cached)
			}
			metric(locales.CacheHit(), hit, reads, readTip)
		}
		req := "—"
		if a.counted {
			req = requestCount(a.requests, a.partialRequests)
		}
		sessions := ""
		if a.sessions > 0 {
			sessions = locales.SessionCount(fmtCount(a.sessions))
		}
		metric(locales.Requests(), req, sessions, "")
	})
}

func aiTrend(st *appState, h *domain.History, agent string, a aiAggregate, barsMode, showCache *ui.Signal[bool]) {
	mode := st.aiChartMode.Get()
	if a.input+a.output+a.daily == 0 {
		mode = "requests"
	} else if mode == "requests" && !a.counted || mode == "split" && a.input+a.output == 0 {
		mode = "total"
	}
	useBars := mode != "split" && barsMode.Get()
	includeCache := mode == "split" && a.cached > 0 && showCache.Get()
	st.section().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
		sectionHeader(locales.UsageTrend(), func() {
			cadence := trendCadence(h)
			if a.daily > 0 {
				cadence = locales.AiDay()
			}
			ui.Text(cadence).Style(stMuted)
			if mode != "split" {
				pageTabs(barsMode, choice[bool]{false, locales.AiLines()}, choice[bool]{true, locales.AiBars()})
			} else if a.cached > 0 {
				ui.Switch(showCache, locales.CacheRead()).Label(locales.CacheRead())
			}
		})
		ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(4), s.Align(s.Center)).Children(func() {
			tab := func(id, label string) {
				ui.Text(label).Style(stRangeTab, s.When(func() bool { return mode == id }, stRangeTabActive)).Label(locales.AiTrendLabel(label)).OnClick(func() { st.aiChartMode.Set(id) })
			}
			if a.input+a.output+a.daily > 0 {
				tab("total", locales.WithCacheReads())
				tab("tokens", locales.NoCacheReads())
				if a.input+a.output > 0 {
					tab("split", locales.AiSplit())
				}
			}
			if a.counted {
				tab("requests", locales.Requests())
			}
		})
		slots := trendSlots(h)
		days := h.Window.Daily() || a.daily > 0
		if days && len(h.Days) > 0 {
			slots = h.Days
		}
		bars := make([]barDatum, len(slots))
		name := locales.TotalTokens()
		if mode == "requests" {
			name = locales.Requests()
		} else if mode == "tokens" {
			name = locales.NoCacheReads()
		}
		lines := []trendLine{{name: name, color: colAccent, points: bars}}
		if mode == "split" {
			lines = []trendLine{{name: locales.AiNetInput(), color: colAccent, points: bars}, {name: locales.Output(), color: colTeal, points: make([]barDatum, len(slots))}}
			if includeCache {
				lines = append(lines, trendLine{name: locales.CacheRead(), color: colAmber, points: make([]barDatum, len(slots))})
			}
		}
		for i, b := range slots {
			x := b.AI
			if agent != "all" {
				x = b.AIByAgent[agent]
			}
			d := barDatum{Label: formatAxisHour(b.StartMS, days), HasData: x.Events > 0 || x.InputTokens+x.OutputTokens+x.DailyTokens > 0}
			if !days && len(h.AIIntervals) > 0 {
				d.Label = time.UnixMilli(b.StartMS).Format("15:04")
			}
			switch mode {
			case "requests":
				d.Value, d.HasData = float64(x.Requests), x.CountedEvents > 0
				d.Tip = fmt.Sprintf(locales.ModelRequests(), requestCount(x.Requests, x.CountedEvents < x.Events))
			case "split":
				values := [3]int64{x.InputTokens - x.CachedTokens, x.OutputTokens, x.CachedTokens}
				for j, v := range values[:len(lines)] {
					lines[j].points[i] = barDatum{Value: float64(v), HasData: x.Events > 0 || x.InputTokens+x.OutputTokens > 0, Tip: fmt.Sprintf("%d Token", v)}
				}
				continue
			default:
				n := x.InputTokens + x.OutputTokens + x.DailyTokens
				if mode == "tokens" {
					n -= x.CachedTokens
				}
				d.Value, d.Tip = float64(n), fmt.Sprintf("%d Token", n)
			}
			if useBars {
				d.Tip = time.UnixMilli(b.StartMS).Format("01/02 15:04") + " · " + d.Tip
			}
			bars[i] = d
		}
		if useBars {
			bucketBarChart(locales.AiTrend(), 116, bars, colAccent)
			return
		}
		trendChart(locales.AiTrend(), slots, lines, 0, func(v float64) string { return fmtCount(int64(v)) })
	})
}

func (st *appState) aiModels(src []domain.AITotal, col *ui.Signal[string], desc *ui.Signal[bool]) {
	key, down := col.Get(), desc.Get()
	rows := slices.Clone(src)
	fresh := func(r domain.AITotal) int64 {
		return number(r.InputTokens) - number(r.CachedTokens) - number(r.CacheWriteTokens)
	}
	total := func(r domain.AITotal) int64 {
		return number(r.InputTokens) + number(r.OutputTokens) + r.DailyTokens
	}
	by := func(r domain.AITotal) int64 {
		switch key {
		case "fresh":
			return fresh(r)
		case "cached":
			return number(r.CachedTokens)
		case "output":
			return number(r.OutputTokens)
		case "requests":
			return number(r.Requests)
		}
		return total(r)
	}
	slices.SortFunc(rows, func(a, b domain.AITotal) int {
		x := cmp.Compare(by(a), by(b))
		if down {
			x = -x
		}
		return cmp.Or(x, cmp.Compare(a.Model, b.Model))
	})
	showTotal := slices.ContainsFunc(rows, func(r domain.AITotal) bool { return r.DailyTokens > 0 })
	cols := s.Of(s.Width(s.Fill), s.Columns(s.Tracks(s.Fixed(84), s.Fr(1), s.Fixed(84), s.Fixed(84), s.Fixed(84), s.Fixed(84))), s.Gap(8),
		s.When(narrowWindow(), s.Columns(s.Tracks(s.Fixed(62), s.Fr(1), s.Fixed(70), s.Fixed(76), s.Fixed(55), s.Fixed(56))), s.Gap(7)))
	if showTotal {
		cols = s.Of(s.Width(s.Fill), s.Columns(s.Tracks(s.Fixed(80), s.Fr(1), s.Fixed(76), s.Fixed(76), s.Fixed(76), s.Fixed(76), s.Fixed(76))), s.Gap(8),
			s.When(narrowWindow(), s.Columns(s.Tracks(s.Fixed(55), s.Fr(1), s.Fixed(64), s.Fixed(69), s.Fixed(52), s.Fixed(52), s.Fixed(56))), s.Gap(4)))
	}
	st.section().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
		ui.Box().Style(cols).Children(func() {
			ui.Text(locales.Source()).Style(stMicroLabel)
			ui.Text(locales.Model()).Style(stMicroLabel)
			header := func(label, id string) {
				sortableColHeader(label, id, key, down, func(k string) { toggleSort(col, desc, k) })
			}
			header(locales.Requests(), "requests")
			header(locales.FreshInput(), "fresh")
			header(locales.Cache(), "cached")
			header(locales.Output(), "output")
			if showTotal {
				header(locales.Total(), "tokens")
			}
		})
		for _, r := range rows {
			ui.Box().Style(cols, s.Align(s.Center)).Children(func() {
				ui.Text(friendlyAgent(r.Agent, r.Source)).Style(stMuted, s.SingleLine(true))
				modelTip := r.Model
				if r.Provider != "" && r.Provider != "unknown" {
					modelTip = r.Provider + " · " + r.Model
				}
				ui.Text(r.Model).Style(stBody, s.SingleLine(true)).Tooltip(modelTip)
				cell := func(str string) { ui.Text(str).Style(stNumMuted, s.TextAlign(s.End)) }
				count := func(p *int64) {
					if p == nil {
						cell("—")
					} else {
						cell(fmtCount(*p))
					}
				}
				if r.Requests != nil {
					cell(requestCount(*r.Requests, r.PartialRequests))
				} else {
					cell("—")
				}
				if r.InputTokens != nil {
					cell(fmtCount(fresh(r)))
				} else {
					cell("—")
				}
				count(r.CachedTokens)
				count(r.OutputTokens)
				if showTotal {
					if r.InputTokens == nil && r.OutputTokens == nil && r.DailyTokens == 0 {
						cell("—")
					} else {
						cell(fmtCount(total(r)))
					}
				}
			})
		}
	})
}

func legendItem(label, val string, col s.Color) {
	ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
		ui.Box().Style(s.Width(8), s.Height(8), s.Radius(4), s.Background(col))
		ui.Text(label).Style(stMuted)
		ui.Text(val).Style(stNumMuted)
	})
}

func quotaGroups(qs []domain.Quota) (pools map[string][]domain.Quota, general, agy []string) {
	pools = map[string][]domain.Quota{}

	for _, q := range qs {
		name, _ := quotaLabels(q)
		if slices.ContainsFunc(qs, func(other domain.Quota) bool { return other.Source == q.Source && other.Account != q.Account }) {
			name += " · " + q.Account[:min(4, len(q.Account))]
		}
		if len(pools[name]) == 0 {
			if q.Source == "ai:agy" {
				agy = append(agy, name)
			} else {
				general = append(general, name)
			}
		}
		pools[name] = append(pools[name], q)
	}
	for _, windows := range pools {
		slices.SortStableFunc(windows, func(a, b domain.Quota) int {
			if weeklyQuota(a.Scope) == weeklyQuota(b.Scope) {
				return 0
			}
			if weeklyQuota(a.Scope) {
				return 1
			}
			return -1
		})
	}
	return
}

func (st *appState) quotaRings(qs []domain.Quota) {
	// Keep each pair together on narrow windows and separate different accounts.
	pools, general, agy := quotaGroups(qs)
	section := func(label string, width float32, names []string) {
		if len(names) == 0 {
			return
		}
		st.section().Style(s.Width(width), s.Grow(1), s.Gap(10)).Children(func() {
			ui.Text(label).Style(stSecTitle)
			ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(12)).Children(func() {
				for _, name := range names {
					windows := pools[name]
					ui.Column().Style(s.Width(float32(max(122, len(windows)*84))), s.Grow(1), s.MaxWidth(float32(max(156, len(windows)*96))), s.Align(s.Center), s.Gap(6)).Children(func() {
						ui.Text(name).Style(stBody, s.FontWeight(s.Medium), s.MaxWidth(s.Fill), s.SingleLine(true)).TruncateMiddle().Tooltip(name)
						ui.Box().Style(s.Width(s.Fill), s.Columns(s.Repeat(len(windows), s.Fr(1)))).Children(func() {
							for _, q := range windows {
								renderQuotaRing(q)
							}
						})
					})
				}
			})
		})
	}
	ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(18)).Children(func() {
		section(locales.QuotaWindows(), 260, general)
		label := friendlyAgent("agy", "")
		if len(general) == 0 {
			label = locales.QuotaWindows() + " · " + label
		}
		section(label, 360, agy)
	})
}

func renderQuotaRing(q domain.Quota) {
	_, period := quotaLabels(q)
	if q.CreditsLeft != nil && q.CreditLimit != nil {
		period = fmt.Sprintf("%g / %g", *q.CreditsLeft, *q.CreditLimit)
	}
	stamp := func(ms int64) string { return time.UnixMilli(ms).Format("01/02 15:04") }
	left := number(q.Remaining)
	if q.UsedPct != nil {
		left = math.Round((100-*q.UsedPct)*100) / 100
	}
	tip := friendlyQuotaTitle(q) + " · " + fmt.Sprintf(locales.QuotaLast(), fmt.Sprint(left))
	if q.StartRemaining != nil {
		delta := math.Round((left-*q.StartRemaining)*100) / 100
		tip += "\n" + fmt.Sprintf(locales.QuotaDelta(), delta) + "\n" + fmt.Sprintf(locales.QuotaSamples(), stamp(q.StartMS), stamp(q.AtMS))
		if delta != 0 && q.Source == "ai:codex" {
			period += fmt.Sprintf(" · %g%% → %g%%", *q.StartRemaining, left)
		}
	} else {
		tip += "\n" + fmt.Sprintf(locales.QuotaSample(), stamp(q.AtMS))
	}
	if q.ResetMS != nil {
		tip += "\n" + fmt.Sprintf(locales.QuotaResetAt(), stamp(*q.ResetMS))
	}
	ui.Column().Style(s.Align(s.Center), s.Gap(5)).Tooltip(tip).Children(func() {
		quotaDial(left, 58, 4, 13)
		ui.Text(period).Style(stMuted, s.FontSize(11), s.SingleLine(true))
	})
}

func quotaDial(left float64, size, stroke, font float32) {
	color := colTeal
	if left < 15 {
		color = colRose
	} else if left < 35 {
		color = colAmber
	}
	text := fmt.Sprintf("%.0f%%", left)
	if left > 0 && left < 1 {
		text = "<1%"
	} else if left > 99 && left < 100 {
		text = ">99%"
	}
	ui.Box().Style(s.Width(size), s.Height(size), s.Align(s.Center), s.Justify(s.Center)).Draw(func(p *ui.Painter, r ui.Rect) {
		drawProgressRing(p, r, left, stroke, color)
	}).Children(func() { ui.Text(text).Style(stNum, s.FontSize(font), s.FontWeight(s.Semibold)) })
}

// Measure the persistent parent so replacing live readings doesn't first
// resize a fit-to-content popover around an unmeasured grid.
func (ctrl *screenshots) compactQuotas(qs []domain.Quota, nowMS int64, available func() float32) {
	pools, general, agy := quotaGroups(qs)
	names := append(general, agy...)
	const cell, gap = float32(44), float32(4)
	var required, widest float32
	var tracks []s.Track
	for _, name := range names {
		width := max(56, cell*float32(len(pools[name])))
		required += width + gap
		widest = max(widest, width)
		tracks = append(tracks, s.Fr(width))
	}
	grid := ctrl.target(ui.Box()).Style(s.Width(s.Fill), s.GapX(gap), s.GapY(14))
	singleRow := s.Tracks(tracks...)
	grid.Style(s.Columns(func() s.TrackList {
		width := available() + gap
		if width >= required || width <= gap {
			return singleRow
		}
		// Balance wrapped rows so four groups never split three plus one.
		capacity := max(1, int(width/(widest+gap)))
		rows := (len(names) + capacity - 1) / capacity
		return s.Repeat((len(names)+rows-1)/rows, s.Fr(1))
	})).Children(func() {
		for _, name := range names {
			group := pools[name]
			ui.Column().Style(s.MinWidth(0), s.Align(s.Center), s.Gap(6)).Children(func() {
				ui.Text(name).Style(stBody, s.FontSize(11), s.FontWeight(s.Medium), s.Width(s.Fill), s.TextAlign(s.Center), s.MaxLines(1)).TruncateMiddle().Tooltip(name)
				ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Justify(s.Center), s.GapY(8)).Children(func() {
					for _, q := range group {
						_, period := quotaLabels(q)

						tip := friendlyQuotaTitle(q)
						if q.AtMS > 0 {
							tip += "\n" + fmt.Sprintf(locales.QuotaSample(), time.UnixMilli(q.AtMS).Format("01/02 15:04:05"))
						}
						if q.ResetMS != nil {
							tip += " · " + fmtResetUntil(*q.ResetMS, nowMS)
						}
						ui.Column().Style(s.Width(cell), s.NoShrink(true), s.Align(s.Center), s.Gap(2)).Tooltip(tip).Children(func() {
							if q.Remaining != nil && q.Unit != nil && *q.Unit == "percent" {
								quotaDial(*q.Remaining, 38, 2.6, 10)
							} else if q.BalanceMicros != nil && q.Currency != nil {
								ui.Text(fmtMoney(*q.BalanceMicros, *q.Currency)).Style(stMuted)
							} else if q.UsedPct != nil {
								quotaDial(100-*q.UsedPct, 38, 2.6, 10)
							}
							ui.Text(period).Style(stMuted, s.FontSize(10.5), s.Width(s.Fill), s.TextAlign(s.Center), s.SingleLine(true))
						})
					}
				})
			})
		}
	})
}
