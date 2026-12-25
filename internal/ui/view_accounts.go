package ui

import (
	"cmp"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"shihen/internal/domain"
	"shihen/internal/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func viewAccounts(st *appState) {
	ui.Column().Style(pageLayout()).Children(func() {
		ui.Dynamic(func() {
			f := st.historyFrame.Get()
			if f != nil && f.History != nil && len(f.History.LiveQuotas) > 0 {
				st.quotaRings(f.History.LiveQuotas)
			}
		})
		st.section().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
			sectionHeader(locales.BillApiAccounts(), func() {
				if st.host.Accounts != nil {
					ui.Text(locales.BillManage()).Style(stInlineLink).OnClick(func() { st.openSettings(settingsAccounts) })
				}
			})
			ui.Text(func() string {
				if len(st.accountViews.Get()) == 0 {
					return locales.BillEmpty()
				}
				return locales.BillScope()
			}).Style(stMuted, s.Width(s.Fill))
		})
		ui.Dynamic(func() {
			for _, v := range st.accountViews.Get() {
				accountReport(st, v)
			}
		})
	})
}

func accountReport(st *appState, v domain.AccountView) {
	r := v.Report
	paused := !v.Enabled || !st.aiEnabled.Get()
	section := st.section().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
				ui.Text(v.Name).Style(stSecTitle, s.SingleLine(true)).Tooltip(v.Name)
				service := accountProviderName(v.Provider)
				var parts []string
				if !strings.EqualFold(service, v.Name) {
					parts = append(parts, service)
				}
				if r.Plan != "" && !strings.EqualFold(r.Plan, service) && !strings.HasSuffix(strings.ToLower(service), " "+strings.ToLower(r.Plan)) {
					parts = append(parts, r.Plan)
				}
				switch v.Provider {
				case domain.ProviderCopilot, domain.ProviderDevin, domain.ProviderBailian:
					if v.ProjectID != "" {
						parts = append(parts, v.ProjectID)
					}
				case domain.ProviderOpenAI, domain.ProviderAnthropic:
					scope := locales.BillOrganization()
					if v.ProjectID != "" {
						scope = locales.BillProject(v.ProjectID)
					}
					parts = append(parts, scope)
				}
				if details := strings.Join(parts, " · "); details != "" {
					ui.Text(details).Style(stMuted, s.SingleLine(true)).Tooltip(details)
				}
			})
			ui.Column().Style(s.Align(s.End), s.NoShrink(true), s.Gap(2)).Children(func() {
				switch {
				case paused:
					ui.Text(locales.BillPaused()).Style(stMuted)
				case v.Busy:
					ui.Text(locales.BillSyncing()).Style(stMuted)
				case st.host.Accounts != nil:
					ui.Row().Style(stInlineLink, s.Align(s.Center), s.Gap(5), s.Padding(2, 6), s.Margin(0, -6, 0, 0)).Label(locales.BillRefreshLabel(v.Name)).OnClick(func() { st.refreshAccount(v.ID) }).Children(func() { ui.Icon(icoRefresh).Style(stChevron); ui.Text(locales.BillRefresh()) })
				}
				if r.AtMS > 0 {
					ui.Text(locales.BillUpdated(time.UnixMilli(r.AtMS).Format("01/02 15:04"))).Style(stSubtle)
				}
			})
		})
		if v.LocalAgents != "" {
			ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(5), s.Align(s.Center)).Children(func() {
				ui.Text(locales.AcctTools()).Style(stMicroLabel)
				for _, id := range strings.Fields(v.LocalAgents) {
					ui.Text(friendlyAgent(id, "")).Style(stInlineLink, s.TextColor(colAccent)).OnClick(func() { st.aiAgent.Set(id); st.showAccounts.Set(false) })
				}
			})
		}
		if v.Error != nil {
			ui.Text(accountErrorText(v.Error)).Style(stMuted, s.TextColor(colRose), s.Width(s.Fill))
			if v.Error == domain.ErrAccountChanged {
				return
			}
		}
		if r.AtMS == 0 {
			if !v.Busy && v.Error == nil {
				ui.Text(locales.BillPending()).Style(stMuted)
			}
			return
		}
		if len(r.Windows) > 0 {
			ui.Box().Style(s.Width(s.Fill), s.Columns(s.RepeatAutoFit(s.Fr(1).Min(212))), s.Gap(14)).Children(func() {
				for _, window := range r.Windows {
					planWindow(st, window)
				}
			})
		}
		for _, b := range r.Balances {
			billMetricRow(func() {
				billMetric(locales.BillBalance(), billMoney(&b.TotalMicros, b.Currency))
				if b.GrantedMicros != nil || b.ToppedUpMicros != nil {
					billMetric(locales.BillPaid(), billMoney(b.ToppedUpMicros, b.Currency))
					billMetric(locales.BillGranted(), billMoney(b.GrantedMicros, b.Currency))
				}
			})
		}
		switch v.Provider {
		case domain.ProviderOpenRouter:
			if len(r.Balances) == 0 {
				ui.Text(locales.BillCreditAccess()).Style(stMuted)
			}
			ui.Text(locales.BillKeyUsage()).Style(stBody, s.FontWeight(s.Medium))
			billMetricRow(func() {
				billMetric(locales.BillKeyDay(), billMoney(r.DailyMicros, "USD"))
				billMetric(locales.BillKeyWeek(), billMoney(r.WeeklyMicros, "USD"))
				billMetric(locales.BillKeyMonth(), billMoney(r.MonthlyMicros, "USD"))
				if r.KeyLimitMicros != nil || r.KeyRemainingMicros != nil {
					billMetric(locales.BillKeyLeft(), billMoney(r.KeyRemainingMicros, "USD"))
					billMetric(locales.BillKeyLimit(), billMoney(r.KeyLimitMicros, "USD"))
				}
			})
		case domain.ProviderDeepSeek, domain.ProviderOpenCodeZen, domain.ProviderMoonshot, domain.ProviderMoonshotIntl:
			if len(r.Balances) == 0 {
				billMetric(locales.BillBalance(), "—")
			}
		}
		if len(r.Days) > 0 || v.Provider == domain.ProviderOpenAI {
			billHistory(r, v.Provider)
		} else if v.Provider == domain.ProviderBailian || v.Provider == domain.ProviderAnthropic {
			ui.Text(locales.AcctNoData()).Style(stMuted)
		}
	})
	if v.ID != "" && st.revealAccountID == v.ID {
		st.revealAccountID = ""
		section.ScrollIntoView(ui.ScrollIntoViewOptions{Align: s.Start})
	}
}

func planWindowLabel(raw string) string {
	label := strings.TrimSpace(raw)
	prefix := ""
	if i := strings.LastIndex(label, " · "); i >= 0 {
		prefix, label = label[:i+len(" · ")], label[i+len(" · "):]
	}
	switch strings.ToLower(label) {
	case "":
		label = locales.PlanQuota()
	case "daily":
		label = locales.PlanDaily()
	case "weekly":
		label = locales.PlanWeekly()
	case "monthly":
		label = locales.PlanMonthly()
	case "rolling":
		label = locales.PlanRolling()
	case "on-demand":
		label = locales.PlanOnDemand()
	case "included":
		label = locales.PlanIncluded()
	case "current-cycle":
		label = locales.PlanCycle()
	case "billed":
		label = locales.PlanBilled()
	case "purchased":
		label = locales.PlanPurchased()
	case "free":
		label = locales.PlanFree()
	case "5h":
		label = locales.QuotaShort()
	case "7d":
		label = locales.QuotaWeek()
	case "30d":
		label = locales.DaysThirty()
	}
	return prefix + label
}

func planAmount(value float64, unit string) string {
	n := strconv.FormatFloat(math.Round(value*1e6)/1e6, 'f', -1, 64)
	if value >= 1000 && value < 1e15 && math.Trunc(value) == value {
		n = fmtCount(int64(value))
	}
	switch strings.ToLower(unit) {
	case "usd", "cny":
		micros := int64(math.Round(value * 1e6))
		return billMoney(&micros, strings.ToUpper(unit))
	case "requests":
		return fmt.Sprintf(locales.ModelRequests(), n)
	case "tokens":
		return locales.PlanTokens(n)
	case "credits":
		return locales.PlanCredits(n)
	case "percent":
		return n + "%"
	}
	return strings.TrimSpace(n + " " + unit)
}

// A provider may report just a percentage or an amount without its cap.
// Only show a gauge when a fraction is actually known.
func planReading(w domain.APIWindow) (string, *float64) {
	left, pct := w.Remaining, w.RemainingPct
	if left == nil && w.Used != nil && w.Limit != nil {
		left = new(max(0, *w.Limit-*w.Used))
	}
	if pct == nil {
		switch {
		case strings.EqualFold(w.Unit, "percent"):
			if left != nil {
				pct = left
			} else if w.Used != nil {
				pct = new(100 - *w.Used)
			}
		case left != nil && w.Limit != nil && *w.Limit > 0:
			pct = new(*left / *w.Limit * 100)
		}
	}
	if pct != nil {
		pct = new(min(100, max(0, *pct)))
	}
	format := func(v float64) string { return planAmount(v, w.Unit) }
	switch {
	case left != nil && !strings.EqualFold(w.Unit, "percent"):
		value := format(*left)
		if w.Limit != nil {
			switch strings.ToLower(w.Unit) {
			case "requests", "tokens", "credits":
				value = planAmount(*left, "") + " / " + format(*w.Limit)
			default:
				value += " / " + format(*w.Limit)
			}
		}
		return locales.PlanRemaining(value), pct
	case pct != nil:
		return locales.PlanRemaining(planAmount(math.Round(*pct*10)/10, "percent")), pct
	case w.Used != nil:
		return locales.PlanUsed(format(*w.Used)), nil
	case w.Limit != nil:
		return locales.PlanCap(format(*w.Limit)), nil
	}
	return "—", nil
}

func planWindow(st *appState, w domain.APIWindow) {
	label := planWindowLabel(w.Label)
	text, pct := planReading(w)
	ui.DynamicOn(func() bool {
		f := st.snap.Get()
		return w.ResetMS > 0 && f != nil && f.AsOfMS >= w.ResetMS
	}, func(expired bool) {
		st.shoot.target(ui.Row()).Style(s.Width(s.Fill), s.MinWidth(0), s.Align(s.Center), s.Gap(10)).Children(func() {
			if pct != nil && !expired {
				quotaDial(*pct, 44, 3, 11)
			}
			ui.Column().Style(s.MinWidth(0), s.Grow(1), s.Gap(3)).Children(func() {
				caption := label
				if !expired && pct != nil && strings.EqualFold(w.Unit, "percent") {
					caption += " · " + locales.QuotaWindows()
				}
				ui.Text(caption).Style(stMicroLabel, s.SingleLine(true)).Tooltip(caption)
				if expired {
					ui.Text(locales.PlanResetPassed()).Style(stMuted)
					return
				}
				if pct == nil || !strings.EqualFold(w.Unit, "percent") {
					ui.Text(text).Style(stNum, s.SingleLine(true)).Tooltip(text)
				}
				if w.ResetMS > 0 {
					ui.Text(fmt.Sprintf(locales.QuotaResetAt(), time.UnixMilli(w.ResetMS).Format("01/02 15:04"))).Style(stSubtle)
				}
			})
		})
	})
}

func billMoney(amount *int64, currency string) string {
	if amount == nil {
		return "—"
	}
	if *amount != 0 && *amount < 10_000 && *amount > -10_000 {
		return strings.TrimRight(fmt.Sprintf("%.6f", float64(*amount)/1e6), "0") + " " + currency
	}
	return fmtMoney(*amount, currency)
}

func billMetricRow(content func()) {
	ui.Box().Style(s.Width(s.Fill), s.Columns(s.RepeatAutoFit(s.Fr(1).Min(128))), s.Gap(12)).Children(content)
}

func billMetric(label, value string) {
	ui.Column().Style(s.Gap(4), s.MinWidth(0)).Children(func() {
		ui.Text(label).Style(stMicroLabel, s.SingleLine(true))
		ui.Text(value).Style(stKPIVal, s.FontSize(20), s.SingleLine(true)).Tooltip(value)
	})
}

type billSeries struct {
	bars  []barDatum
	count int
	total int64
}

// Keep gaps in the UTC day axis. A missing sample is different from an
// explicit zero charge, especially when an account is paused.
func billData(report domain.APIReport) (map[string]*billSeries, []domain.APIModelUsage) {
	const n = 30
	end := time.UnixMilli(report.AtMS).UTC().Truncate(24 * time.Hour)
	start := end.AddDate(0, 0, 1-n)
	series := make(map[string]*billSeries)
	models := make(map[string]domain.APIModelUsage)
	for _, d := range report.Days {
		date := time.UnixMilli(d.StartMS).UTC()
		if date.Before(start) || date.After(end) {
			continue
		}
		for _, m := range d.Models {
			row := models[m.Model]
			row.Model = m.Model
			row.InputTokens += m.InputTokens
			row.OutputTokens += m.OutputTokens
			row.CachedTokens += m.CachedTokens
			row.Requests += m.Requests
			models[m.Model] = row
		}
		if d.CostMicros == nil {
			continue
		}
		currency := strings.ToUpper(d.Currency)
		line := series[currency]
		if line == nil {
			line = &billSeries{bars: make([]barDatum, n)}
			for i := range line.bars {
				line.bars[i].Label = start.AddDate(0, 0, i).Format("01/02")
			}
			series[currency] = line
		}
		i := int(date.Sub(start) / (24 * time.Hour))
		bar := &line.bars[i]
		bar.HasData = true
		bar.Value = float64(*d.CostMicros) / 1e6
		bar.Tip = date.Format(time.DateOnly) + " UTC · " + billMoney(d.CostMicros, currency)
		line.total += *d.CostMicros
		line.count++
	}
	rows := slices.SortedFunc(maps.Values(models), func(a, b domain.APIModelUsage) int {
		return cmp.Or(cmp.Compare(b.InputTokens+b.OutputTokens, a.InputTokens+a.OutputTokens), cmp.Compare(a.Model, b.Model))
	})
	return series, rows
}

func billHistory(r domain.APIReport, provider string) {
	series, rows := billData(r)
	if provider == domain.ProviderOpenAI && len(series) == 0 {
		billMetric(locales.BillAmounts()+" · "+locales.BillWindow(), "—")
	}
	for _, currency := range slices.Sorted(maps.Keys(series)) {
		line := series[currency]
		if provider == domain.ProviderOpenRouter && line.count == 1 {
			continue
		}
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Wrap(true), s.Gap(8)).Children(func() {
			ui.Text(locales.BillSpend()).Style(stBody, s.FontWeight(s.Medium))
			ui.Text(locales.BillWindow()).Style(stSubtle)
			ui.Spacer()
			ui.Text(locales.BillDayCount(fmt.Sprint(line.count))).Style(stSubtle)
			ui.Text(billMoney(&line.total, currency)).Style(stNum).Tooltip(locales.BillAmounts())
		})
		bucketBarChart(locales.BillSpend(), 86, line.bars, colTeal)
	}
	if len(rows) == 0 {
		return
	}
	ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
		ui.Text(locales.AiUsage()).Style(stBody, s.FontWeight(s.Medium))
		ui.Text(locales.BillWindow()).Style(stSubtle)
	})
	grid := s.Of(s.Width(s.Fill), s.Columns(s.Tracks(s.Fr(1), s.Fixed(72), s.Fixed(72), s.Fixed(72), s.Fixed(72))), s.Gap(8),
		s.When(narrowWindow(), s.Columns(s.Tracks(s.Fr(1), s.Fixed(58), s.Fixed(58), s.Fixed(58), s.Fixed(58))), s.Gap(4)))
	ui.Box().Style(grid).Children(func() {
		ui.Text(locales.Model()).Style(stMicroLabel)
		for _, label := range []string{locales.BillInput(), locales.Cache(), locales.Output(), locales.Requests()} {
			ui.Text(label).Style(stMicroLabel, s.TextAlign(s.End), s.SingleLine(true)).Tooltip(label)
		}
	})
	for _, m := range rows {
		ui.Box().Style(grid).Children(func() {
			ui.Text(m.Model).Style(stBody, s.SingleLine(true)).Tooltip(m.Model)
			for _, v := range []int64{m.InputTokens, m.CachedTokens, m.OutputTokens, m.Requests} {
				ui.Text(fmtCount(v)).Style(stNumMuted, s.TextAlign(s.End)).Tooltip(fmt.Sprint(v))
			}
		})
	}
}
