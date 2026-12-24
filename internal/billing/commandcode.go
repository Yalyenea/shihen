package billing

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"shihen/internal/domain"
)

const commandCodeBilling = "https://api.commandcode.ai/alpha/billing/"

type commandCodeLimit struct {
	Used, Cap *micros
	ResetAt   json.RawMessage
}

type commandCodeLimits struct {
	FiveHour, Weekly *commandCodeLimit
}

type commandCodeBalance struct {
	Credits *struct {
		MonthlyCredits, MonthlyCreditsGranted *micros
		PurchasedCredits, FreeCredits         *micros
		WindowLimits                          *commandCodeLimits
	}
	WindowLimits *commandCodeLimits
}

type commandCodePlan struct {
	PlanID, Status   string
	CurrentPeriodEnd json.RawMessage
}

// Command Code reports reset times as ISO 8601 or Unix seconds/milliseconds.
// A missing reset does not invalidate the credit reading.
func commandCodeReset(raw json.RawMessage) int64 {
	s := strings.Trim(string(raw), `"`)
	if stamp, err := strconv.ParseInt(s, 10, 64); err == nil {
		if stamp > 0 && stamp < 1e10 {
			return stamp * 1000
		}
		if stamp >= 1e12 && stamp < 1e13 {
			return stamp
		}
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t.UnixMilli()
	}
	return 0
}

// Credits on some plans buy different amounts of model usage. Do not count
// these as currency or merge pay-as-you-go credits into the capped windows.
func commandCodeWindow(label string, left, cap micros, reset int64) domain.APIWindow {
	w := domain.APIWindow{Label: label, Unit: "credits", Remaining: new(float64(left) / 1e6), ResetMS: reset}
	if cap > 0 && cap >= left {
		w.Limit = new(float64(cap) / 1e6)
		w.Used = new(float64(cap-left) / 1e6)
		w.RemainingPct = new(100 * float64(left) / float64(cap))
	}
	return w
}

func (c *client) commandCode(ctx context.Context, _ domain.APIAccount, now time.Time) (domain.APIReport, error) {
	var response struct {
		commandCodeBalance
		Success *bool
		Data    *commandCodeBalance
	}
	if err := c.get(ctx, commandCodeBilling+"credits", &response); err != nil {
		return domain.APIReport{}, err
	}
	b := &response.commandCodeBalance
	if response.Data != nil {
		b = response.Data
	}
	if (response.Success != nil && !*response.Success) || b.Credits == nil {
		return domain.APIReport{}, domain.ErrAccountResponse
	}
	var report domain.APIReport
	credits := b.Credits
	limits := b.WindowLimits
	if limits == nil {
		limits = credits.WindowLimits
	}
	if limits != nil {
		for _, item := range []struct {
			label string
			limit *commandCodeLimit
		}{{"5h", limits.FiveHour}, {"weekly", limits.Weekly}} {
			l := item.limit
			if l == nil || l.Cap == nil || *l.Cap == 0 {
				continue
			}
			if *l.Cap < 0 || l.Used == nil || *l.Used < 0 {
				return domain.APIReport{}, domain.ErrAccountResponse
			}
			w := commandCodeWindow(item.label, max(0, *l.Cap-*l.Used), *l.Cap, commandCodeReset(l.ResetAt))
			w.Used = new(float64(*l.Used) / 1e6)
			report.Windows = append(report.Windows, w)
		}
	}
	if credits.MonthlyCredits != nil {
		var grant micros
		if credits.MonthlyCreditsGranted != nil {
			grant = *credits.MonthlyCreditsGranted
		}
		if grant < 0 || *credits.MonthlyCredits < 0 {
			return domain.APIReport{}, domain.ErrAccountResponse
		}
		monthly := commandCodeWindow("monthly", *credits.MonthlyCredits, grant, 0)
		plan, err := c.commandCodeSubscription(ctx)
		if err != nil {
			return domain.APIReport{}, err
		}
		report.Plan = plan.PlanID
		if reset := commandCodeReset(plan.CurrentPeriodEnd); reset > now.UnixMilli() {
			monthly.ResetMS = reset
		}
		report.Windows = append(report.Windows, monthly)
	}
	for _, extra := range []struct {
		label string
		left  *micros
	}{{"purchased", credits.PurchasedCredits}, {"free", credits.FreeCredits}} {
		if extra.left == nil || *extra.left == 0 && len(report.Windows) > 0 {
			continue
		}
		if *extra.left < 0 {
			return domain.APIReport{}, domain.ErrAccountResponse
		}
		report.Windows = append(report.Windows, commandCodeWindow(extra.label, *extra.left, 0, 0))
	}
	if len(report.Windows) == 0 {
		return domain.APIReport{}, domain.ErrAccountResponse
	}
	return report, nil
}

// Subscription metadata is optional. A failed lookup must not turn
// the account into a free plan or invent a monthly grant.
func (c *client) commandCodeSubscription(ctx context.Context) (commandCodePlan, error) {
	var sub struct {
		commandCodePlan
		Success *bool
		Data    *commandCodePlan
	}
	lookup, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	err := c.get(lookup, commandCodeBilling+"subscriptions", &sub)
	if ctx.Err() != nil {
		return commandCodePlan{}, ctx.Err()
	}
	if err == domain.ErrAccountNetwork || err == domain.ErrAccountResponse || err == context.DeadlineExceeded {
		return commandCodePlan{}, nil
	}
	if err != nil || sub.Success != nil && !*sub.Success {
		return commandCodePlan{}, err
	}
	plan := sub.commandCodePlan
	if sub.Data != nil {
		plan = *sub.Data
	}
	if len(plan.PlanID) > 128 || strings.ContainsAny(plan.PlanID, "\r\n\t") || strings.Contains(plan.PlanID, c.key) {
		return commandCodePlan{}, domain.ErrAccountResponse
	}
	if plan.Status != "active" && plan.Status != "trialing" && plan.Status != "" {
		return commandCodePlan{}, nil
	}
	return plan, nil
}
