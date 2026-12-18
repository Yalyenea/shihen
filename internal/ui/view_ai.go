package ui

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strings"

	"shihen/internal/domain"
	"shihen/internal/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type aiRowSummary struct {
	Item        domain.AITotal
	AgentLabel  string
	InTotal     int64
	Cached      int64
	Fresh       int64
	OutTotal    int64
	Requests    int64
	Sessions    int64
	CostMicros  int64
	HasCost     bool
	Estimated   bool
	SavedMicros int64
}

func (r aiRowSummary) cacheHitRate() float64 {
	if r.InTotal <= 0 {
		return -1
	}
	return float64(r.Cached) / float64(r.InTotal)
}

type aiAggregate struct {
	Rows        []aiRowSummary
	Agents      []string
	InTotal     int64
	Cached      int64
	Fresh       int64
	OutTotal    int64
	Requests    int64
	Sessions    int64
	CostMicros  int64
	HasCost     bool
	SavedMicros int64
}

func summarizeAI(items []domain.AITotal, filterAgent string) aiAggregate {
	var agg aiAggregate
	agentSet := make(map[string]struct{})
	for _, a := range items {
		lbl := friendlyAgent(a.Agent, a.Source)
		if lbl != "" {
			agentSet[lbl] = struct{}{}
		}
	}
	for name := range agentSet {
		agg.Agents = append(agg.Agents, name)
	}
	slices.Sort(agg.Agents)

	for _, a := range items {
		lbl := friendlyAgent(a.Agent, a.Source)
		if filterAgent != "all" && lbl != filterAgent {
			continue
		}
		var inTok, cacheTok, outTok, reqs, sess int64
		if a.InputTokens != nil {
			inTok = *a.InputTokens
		}
		if a.CachedTokens != nil {
			cacheTok = *a.CachedTokens
		}
		if a.OutputTokens != nil {
			outTok = *a.OutputTokens
		}
		if a.Requests != nil {
			reqs = *a.Requests
		}
		if a.Sessions != nil {
			sess = *a.Sessions
		}
		fresh := max(inTok-cacheTok, 0)

		estCost, saved, okEst := domain.EstimateAICost(a.Model, inTok, cacheTok, outTok, 0, 0)
		var costMicros int64
		hasCost := false
		estimated := a.Estimated
		if a.CostUSDMicros != nil {
			costMicros = *a.CostUSDMicros
			hasCost = true
		} else if okEst && (inTok > 0 || outTok > 0) {
			costMicros = estCost
			hasCost = true
			estimated = true
		}

		row := aiRowSummary{
			Item:        a,
			AgentLabel:  lbl,
			InTotal:     inTok,
			Cached:      cacheTok,
			Fresh:       fresh,
			OutTotal:    outTok,
			Requests:    reqs,
			Sessions:    sess,
			CostMicros:  costMicros,
			HasCost:     hasCost,
			Estimated:   estimated,
			SavedMicros: saved,
		}
		agg.Rows = append(agg.Rows, row)
		agg.InTotal += inTok
		agg.Cached += cacheTok
		agg.Fresh += fresh
		agg.OutTotal += outTok
		agg.Requests += reqs
		agg.Sessions += sess
		if hasCost {
			agg.CostMicros += costMicros
			agg.HasCost = true
		}
		agg.SavedMicros += saved
	}

	slices.SortFunc(agg.Rows, func(a, b aiRowSummary) int {
		return cmp.Or(
			cmp.Compare(b.InTotal+b.OutTotal, a.InTotal+a.OutTotal),
			cmp.Compare(b.CostMicros, a.CostMicros),
			cmp.Compare(a.Item.Model, b.Item.Model),
		)
	})
	return agg
}

func viewAI(st *appState) {
	sortCol := ui.NewSignal("tokens")
	sortDesc := ui.NewSignal(true)

	ui.Column().Style(s.Width(s.Fill), s.Gap(30)).Children(func() {
		// Top filter row: Agent tabs on left, range picker on right.
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Wrap(true), s.Gap(8)).Children(func() {
			ui.Dynamic(func() {
				var items []domain.AITotal
				if snap := st.snap.Get(); snap != nil && snap.History != nil {
					items = snap.History.AI
				}
				agents := summarizeAI(items, "all").Agents
				ui.Row().Style(s.Gap(4), s.Align(s.Center), s.Wrap(true)).Children(func() {
					ui.Text(locales.All()).Style(
						stRangeTab,
						s.When(func() bool { return st.aiAgent.Get() == "all" }, stRangeTabActive),
					).Label(locales.AllSources()).OnClick(func() {
						st.aiAgent.Set("all")
					})
					for _, ag := range agents {
						name := ag
						ui.Text(name).Style(
							stRangeTab,
							s.When(func() bool { return st.aiAgent.Get() == name }, stRangeTabActive),
						).Label(locales.SourceLabel(name)).OnClick(func() {
							st.aiAgent.Set(name)
						})
					}
				})
			})
			rangePicker(st)
		})

		// Primary 4 KPIs (ccusage style).
		metricRow(func() {
			kpi(locales.TotalTokens(), func() string {
				snap := st.snap.Get()
				if snap == nil || snap.History == nil {
					return "—"
				}
				agg := summarizeAI(snap.History.AI, st.aiAgent.Get())
				return fmtCount(agg.InTotal + agg.OutTotal)
			}, nil)

			kpi(locales.CacheHit(), func() string {
				snap := st.snap.Get()
				if snap == nil || snap.History == nil {
					return "—"
				}
				agg := summarizeAI(snap.History.AI, st.aiAgent.Get())
				if agg.InTotal <= 0 {
					return "—"
				}
				return fmt.Sprintf("%.1f%%", float64(agg.Cached)*100/float64(agg.InTotal))
			}, nil)

			kpi(locales.ApiValue(), func() string {
				snap := st.snap.Get()
				if snap == nil || snap.History == nil {
					return "—"
				}
				agg := summarizeAI(snap.History.AI, st.aiAgent.Get())
				if !agg.HasCost {
					return "—"
				}
				return fmtUSD(&agg.CostMicros)
			}, nil)

			kpi(locales.CacheSavings(), func() string {
				snap := st.snap.Get()
				if snap == nil || snap.History == nil {
					return "—"
				}
				agg := summarizeAI(snap.History.AI, st.aiAgent.Get())
				if agg.SavedMicros <= 0 {
					return locales.SessionCount(fmtCount(agg.Sessions))
				}
				return fmtUSD(&agg.SavedMicros)
			}, nil)
		})

		// Token composition bar (Cache Read / Fresh Input / Output).
		ui.Dynamic(func() {
			snap := st.snap.Get()
			if snap == nil || snap.History == nil {
				return
			}
			agg := summarizeAI(snap.History.AI, st.aiAgent.Get())
			tot := agg.InTotal + agg.OutTotal
			if tot <= 0 {
				return
			}
			cachePct := float64(agg.Cached) * 100 / float64(tot)
			freshPct := float64(agg.Fresh) * 100 / float64(tot)
			outPct := math.Max(0, 100-cachePct-freshPct)

			ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
				sectionHeader(locales.TokenMix(), func() {
					ui.Text(fmt.Sprintf(locales.RequestSummary(), fmtCount(agg.Requests), fmtCount(agg.Sessions))).Style(stNumMuted)
				})
				ui.Row().Style(
					s.Width(s.Fill),
					s.Height(7),
					s.Radius(3.5),
					s.Background(colTrack),
					s.Overflow(s.Clip),
					s.Gap(1),
				).Children(func() {
					if cachePct > 0 {
						ui.Box().Style(s.Width(s.Percent(float32(cachePct))), s.Height(s.Fill), s.Background(colTeal))
					}
					if freshPct > 0 {
						ui.Box().Style(s.Width(s.Percent(float32(freshPct))), s.Height(s.Fill), s.Background(colAccent))
					}
					if outPct > 0 {
						ui.Box().Style(s.Width(s.Percent(float32(outPct))), s.Height(s.Fill), s.Background(colAmber))
					}
				})
				ui.Row().Style(s.Width(s.Fill), s.Gap(20), s.Align(s.Center), s.Wrap(true)).Children(func() {
					legendItem(locales.CacheRead(), fmt.Sprintf("%s (%.1f%%)", fmtCount(agg.Cached), cachePct), colTeal)
					legendItem(locales.FreshInput(), fmt.Sprintf("%s (%.1f%%)", fmtCount(agg.Fresh), freshPct), colAccent)
					legendItem(locales.Output(), fmt.Sprintf("%s (%.1f%%)", fmtCount(agg.OutTotal), outPct), colAmber)
				})
			})
		})

		// Usage trend bar chart (Tokens / Cost / Requests), filtered by selected agent via AIByAgent.
		ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
			sectionHeader(locales.UsageTrend(), func() {
				ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
					modeTab := func(id, label string) {
						ui.Text(label).Style(
							stRangeTab,
							s.When(func() bool { return st.aiChartMode.Get() == id }, stRangeTabActive),
						).Label(locales.AiTrendLabel(label)).OnClick(func() {
							st.aiChartMode.Set(id)
						})
					}
					modeTab("tokens", "Token")
					modeTab("cost", locales.Cost())
					modeTab("requests", locales.Requests())
				})
			})
			ui.Dynamic(func() {
				snap := st.snap.Get()
				mode := st.aiChartMode.Get()
				selectedAgent := st.aiAgent.Get()
				if snap == nil || snap.History == nil {
					bucketBarChart(locales.AiTrend(), 122, nil, colAccent)
					return
				}
				h := snap.History
				useDays := h.Window.ToMS-h.Window.FromMS > 36*3600_000 && len(h.Days) > 0
				src := h.Hours
				if useDays {
					src = h.Days
				}
				bars := make([]barDatum, 0, len(src))
				col := colAccent
				if mode == "cost" {
					col = colTeal
				} else if mode == "requests" {
					col = colCyan
				}
				for _, b := range src {
					lbl := formatAxisHour(b.StartMS, useDays)
					ab := aiBucketForAgent(b, selectedAgent)
					totTok := ab.InputTokens + ab.OutputTokens
					switch mode {
					case "cost":
						c := ab.CostUSDMicros
						bars = append(bars, barDatum{
							Label:   lbl,
							Value:   float64(c) / 1e6,
							HasData: ab.Events > 0,
							Tip:     fmt.Sprintf("%s · %s · %s", lbl, fmtUSD(&c), fmtCount(totTok)),
						})
					case "requests":
						reqs := max(ab.Requests, ab.Events)
						bars = append(bars, barDatum{
							Label:   lbl,
							Value:   float64(reqs),
							HasData: ab.Events > 0,
							Tip:     fmt.Sprintf(locales.RequestTip(), lbl, fmtCount(reqs), fmtCount(totTok)),
						})
					default:
						bars = append(bars, barDatum{
							Label:   lbl,
							Value:   float64(totTok),
							HasData: ab.Events > 0,
							Tip:     fmt.Sprintf("%s · %s Token", lbl, fmtCount(totTok)),
						})
					}
				}
				bucketBarChart(locales.AiTrend(), 122, bars, col)
			})
		})

		// Quota windows (CodexBar style), filtered by selected agent and showing freshness.
		ui.Dynamic(func() {
			snap := st.snap.Get()
			selectedAgent := st.aiAgent.Get()
			if snap == nil || snap.History == nil || len(snap.History.Quotas) == 0 {
				return
			}
			var qs []domain.Quota
			for _, q := range snap.History.Quotas {
				if quotaMatchesAgent(q, selectedAgent) {
					qs = append(qs, q)
				}
			}
			if len(qs) == 0 {
				return
			}
			ui.Column().Style(s.Width(s.Fill), s.Gap(14)).Children(func() {
				sectionHeader(locales.QuotaWindows(), nil)
				ui.Box().Style(sectionGrid(36)).Children(func() {
					for _, q := range qs {
						renderAIQuotaRow(q, snap.AsOfMS)
					}
				})
			})
		})

		// Agent share summary when viewing all agents and >=2 agents are present.
		ui.Dynamic(func() {
			snap := st.snap.Get()
			if snap == nil || snap.History == nil || st.aiAgent.Get() != "all" {
				return
			}
			agg := summarizeAI(snap.History.AI, "all")
			if len(agg.Agents) < 2 {
				return
			}
			type agentSum struct {
				Name   string
				Tokens int64
				In     int64
				Cached int64
				Cost   int64
				HasC   bool
			}
			byAgent := make(map[string]*agentSum, len(agg.Agents))
			for _, r := range agg.Rows {
				as := byAgent[r.AgentLabel]
				if as == nil {
					as = &agentSum{Name: r.AgentLabel}
					byAgent[r.AgentLabel] = as
				}
				as.Tokens += r.InTotal + r.OutTotal
				as.In += r.InTotal
				as.Cached += r.Cached
				if r.HasCost {
					as.Cost += r.CostMicros
					as.HasC = true
				}
			}
			list := make([]agentSum, 0, len(byAgent))
			for _, v := range byAgent {
				list = append(list, *v)
			}
			slices.SortFunc(list, func(a, b agentSum) int {
				return cmp.Or(cmp.Compare(b.Tokens, a.Tokens), cmp.Compare(a.Name, b.Name))
			})
			maxTok := max(list[0].Tokens, 1)

			ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
				sectionHeader(locales.ToolSummary(), nil)
				cols := s.Columns(s.Tracks(s.Fixed(86), s.Fr(1), s.Fixed(82), s.Fixed(68), s.Fixed(74)))
				ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
					for _, ag := range list {
						pct := float64(ag.Tokens) * 100 / float64(maxTok)
						hitStr := "—"
						if ag.In > 0 {
							hitStr = fmt.Sprintf("%.0f%%", float64(ag.Cached)*100/float64(ag.In))
						}
						costStr := "—"
						if ag.HasC {
							costStr = fmtUSD(&ag.Cost)
						}
						ui.Box().Style(s.Width(s.Fill), cols, s.Gap(12), s.Align(s.Center)).Children(func() {
							ui.Text(ag.Name).Style(stBody, s.FontWeight(s.Medium), s.NoWrap(true))
							slimBar(pct, colAccent, 5)
							ui.Text(fmtCount(ag.Tokens)).Style(stNum, s.TextAlign(s.End))
							ui.Text(hitStr).Style(stNumMuted, s.TextAlign(s.End))
							ui.Text(costStr).Style(stNumMuted, s.TextAlign(s.End))
						})
					}
				})
			})
		})

		// Model breakdown table with clickable sort headers and local agent scan empty state.
		ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
			sectionHeader(locales.ModelDetails(), func() {
				ui.Text(locales.PricingNote()).Style(stSubtle)
			})
			ui.Dynamic(func() {
				snap := st.snap.Get()
				selectedAgent := st.aiAgent.Get()
				activeCol := sortCol.Get()
				desc := sortDesc.Get()

				if snap == nil || snap.History == nil {
					renderAIEmptyState(snap, selectedAgent)
					return
				}
				agg := summarizeAI(snap.History.AI, selectedAgent)
				if len(agg.Rows) == 0 {
					renderAIEmptyState(snap, selectedAgent)
					return
				}

				rows := slices.Clone(agg.Rows)
				slices.SortFunc(rows, func(a, b aiRowSummary) int {
					var primary int
					switch activeCol {
					case "fresh":
						primary = cmp.Compare(a.Fresh, b.Fresh)
					case "cached":
						primary = cmp.Compare(a.Cached, b.Cached)
					case "hit":
						primary = cmp.Compare(a.cacheHitRate(), b.cacheHitRate())
					case "output":
						primary = cmp.Compare(a.OutTotal, b.OutTotal)
					case "cost":
						if a.HasCost != b.HasCost {
							if a.HasCost {
								return -1
							}
							return 1
						}
						primary = cmp.Compare(a.CostMicros, b.CostMicros)
					default:
						primary = cmp.Compare(a.InTotal+a.OutTotal, b.InTotal+b.OutTotal)
					}
					if desc {
						primary = -primary
					}
					return cmp.Or(
						primary,
						cmp.Compare(b.InTotal+b.OutTotal, a.InTotal+a.OutTotal),
						cmp.Compare(b.CostMicros, a.CostMicros),
						cmp.Compare(a.Item.Model, b.Item.Model),
					)
				})

				onToggle := func(key string) { toggleSort(sortCol, sortDesc, key) }

				cols := s.Of(s.Columns(s.Tracks(s.Fixed(68), s.Fr(1), s.Fixed(74), s.Fixed(62), s.Fixed(62), s.Fixed(62), s.Fixed(68))), s.Gap(12),
					s.When(narrowWindow(), s.Columns(s.Tracks(s.Fixed(62), s.Fr(1), s.Fixed(70), s.Fixed(50), s.Fixed(54), s.Fixed(50), s.Fixed(62))), s.Gap(6)))
				ui.Column().Style(s.Width(s.Fill), s.Margin(0, -10, 0, -10), s.Gap(2)).Children(func() {
					ui.Box().Style(s.Width(s.Fill), cols, s.Padding(4, 10, 6, 10)).Children(func() {
						ui.Text(locales.Source()).Style(stMicroLabel)
						ui.Text(locales.Model()).Style(stMicroLabel)
						sortableColHeader(locales.FreshInput(), "fresh", activeCol, desc, onToggle)
						sortableColHeader(locales.Cache(), "cached", activeCol, desc, onToggle)
						sortableColHeader(locales.HitRate(), "hit", activeCol, desc, onToggle)
						sortableColHeader(locales.Output(), "output", activeCol, desc, onToggle)
						sortableColHeader(locales.Cost(), "cost", activeCol, desc, onToggle)
					})

					for _, r := range rows {
						hitStr := "—"
						if r.InTotal > 0 {
							hitStr = fmt.Sprintf("%.0f%%", float64(r.Cached)*100/float64(r.InTotal))
						}
						costStr := "—"
						if r.HasCost {
							costStr = fmtUSD(&r.CostMicros)
							if r.Estimated {
								costStr = "~" + costStr
							}
						}
						ui.Box().Style(
							s.Width(s.Fill), cols, s.Align(s.Center),
							s.Padding(8, 10),
							s.Radius(10),
							s.Hover(s.Background(colHover)),
						).Children(func() {
							ui.Text(r.AgentLabel).Style(stMuted, s.FontWeight(s.Medium))
							ui.Text(r.Item.Model).Style(stBody, s.FontWeight(s.Medium), s.SingleLine(true)).Tooltip(r.Item.Model)
							ui.Text(fmtCount(r.Fresh)).Style(stNumMuted, s.TextAlign(s.End))
							ui.Text(fmtCount(r.Cached)).Style(stNumMuted, s.TextAlign(s.End))
							ui.Text(hitStr).Style(stNumMuted, s.TextAlign(s.End))
							ui.Text(fmtCount(r.OutTotal)).Style(stNum, s.TextAlign(s.End))
							ui.Text(costStr).Style(stNumMuted, s.TextAlign(s.End))
						})
					}
				})
			})
		})
	})
}

func aiBucketForAgent(b domain.Bucket, selectedAgent string) domain.AIBucket {
	if selectedAgent == "all" {
		return b.AI
	}
	var sum domain.AIBucket
	for k, v := range b.AIByAgent {
		if friendlyAgent(k, "") == selectedAgent {
			sum.InputTokens += v.InputTokens
			sum.CachedTokens += v.CachedTokens
			sum.OutputTokens += v.OutputTokens
			sum.Requests += v.Requests
			sum.CostUSDMicros += v.CostUSDMicros
			sum.Events += v.Events
		}
	}
	return sum
}

func quotaMatchesAgent(q domain.Quota, selectedAgent string) bool {
	if selectedAgent == "all" {
		return true
	}
	if friendlyAgent("", q.Source) == selectedAgent {
		return true
	}
	return friendlyAgent(q.Provider, q.Source) == selectedAgent
}

func renderAIQuotaRow(q domain.Quota, nowMS int64) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(7)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Baseline), s.Gap(10)).Children(func() {
			ui.Text(friendlyQuotaTitle(q)).Style(stBody, s.FontWeight(s.Medium))
			ui.Spacer()
			if q.BalanceMicros != nil && q.Currency != nil {
				ui.Text(fmtMoney(*q.BalanceMicros, *q.Currency)).Style(stNum)
			} else if q.Remaining != nil && q.Unit != nil && *q.Unit == "percent" {
				reset := ""
				if q.ResetMS != nil {
					reset = " · " + fmtResetUntil(*q.ResetMS, nowMS)
				}
				ui.Text(fmt.Sprintf(locales.Remaining(), *q.Remaining, reset)).Style(stNumMuted)
			} else if q.UsedPct != nil {
				ui.Text(fmt.Sprintf(locales.Used(), *q.UsedPct)).Style(stNumMuted)
			}
		})
		if q.Remaining != nil && q.Unit != nil && *q.Unit == "percent" {
			rem := math.Max(0, math.Min(100, *q.Remaining))
			barCol := colTeal
			if rem < 15 {
				barCol = colRose
			} else if rem < 35 {
				barCol = colAmber
			}
			slimBar(rem, barCol, 6)
		} else if q.UsedPct != nil {
			used := math.Max(0, math.Min(100, *q.UsedPct))
			barCol := colTeal
			if used > 90 {
				barCol = colRose
			} else if used > 70 {
				barCol = colAmber
			}
			slimBar(used, barCol, 6)
		}
		if fresh := fmtRelativeFreshness(q.AtMS, nowMS); fresh != "" {
			ui.Text(fresh).Style(stSubtle, s.NoWrap(true))
		}
	})
}

func fmtRelativeFreshness(atMS, nowMS int64) string {
	if atMS <= 0 {
		return ""
	}
	diffMS := nowMS - atMS
	if diffMS < 0 {
		diffMS = 0
	}
	mins := diffMS / 60_000
	switch {
	case mins < 1:
		return locales.UpdatedNow()
	case mins < 60:
		return fmt.Sprintf(locales.UpdatedMinutes(), mins)
	case mins < 24*60:
		return fmt.Sprintf(locales.UpdatedHours(), mins/60)
	default:
		return fmt.Sprintf(locales.UpdatedDays(), mins/(24*60))
	}
}

func renderAIEmptyState(snap *domain.Snapshot, selectedAgent string) {
	msg := locales.NoAIForPeriod()
	if selectedAgent != "all" {
		msg = fmt.Sprintf(locales.NoAgentForPeriod(), selectedAgent)
	}
	ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
		ui.Text(msg).Style(stSubtle)
		if snap == nil {
			return
		}
		var aiStatuses []domain.Status
		for _, cs := range snap.Status {
			if strings.HasPrefix(cs.Source, "ai:") {
				aiStatuses = append(aiStatuses, cs)
			}
		}
		if len(aiStatuses) == 0 {
			return
		}
		slices.SortFunc(aiStatuses, func(a, b domain.Status) int {
			return cmp.Compare(friendlyAgent("", a.Source), friendlyAgent("", b.Source))
		})
		ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(16), s.Align(s.Center)).Children(func() {
			for _, cs := range aiStatuses {
				dotCol, stateLabel := aiScanStateDisplay(cs.State)
				ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
					ui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.Background(dotCol))
					ui.Text(fmt.Sprintf("%s · %s", friendlyAgent("", cs.Source), stateLabel)).Style(stSubtle, s.NoWrap(true))
				})
			}
		})
	})
}

func aiScanStateDisplay(state domain.State) (s.Color, string) {
	switch state {
	case domain.Active:
		return colTeal, locales.Scanned()
	case domain.NeedsPermission:
		return colAmber, locales.ReadDenied()
	case domain.Error:
		return colRose, locales.ScanError()
	default:
		return colSubtle, locales.NoLocalData()
	}
}

func legendItem(label, val string, col s.Color) {
	ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
		ui.Box().Style(s.Width(8), s.Height(8), s.Radius(4), s.Background(col))
		ui.Text(label).Style(stMuted)
		ui.Text(val).Style(stNumMuted)
	})
}
