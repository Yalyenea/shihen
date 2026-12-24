package billing

import (
	"context"
	"encoding/json"
	"time"

	"shihen/internal/domain"
)

type kimiPool struct {
	UsedRatio *float64 `json:"used_ratio"`
	ResetTime string   `json:"reset_time"`
}

type kimiCounts struct {
	Limit, Used, Remaining json.Number
	ResetTime              string
}

func kimiReset(s string) int64 {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return 0
	}
	return t.UnixMilli()
}

func (v kimiCounts) quota(label string) (domain.APIWindow, bool) {
	limit, err := v.Limit.Int64()
	if err != nil || limit <= 0 {
		return domain.APIWindow{}, false
	}
	remaining, err := v.Remaining.Int64()
	if err != nil {
		used, err := v.Used.Int64()
		if err != nil || used < 0 || used > limit {
			return domain.APIWindow{}, false
		}
		remaining = limit - used
	}
	if remaining < 0 || remaining > limit {
		return domain.APIWindow{}, false
	}
	return domain.APIWindow{Label: label, Unit: "requests", Limit: new(float64(limit)), Used: new(float64(limit - remaining)), Remaining: new(float64(remaining)), RemainingPct: new(float64(remaining) / float64(limit) * 100), ResetMS: kimiReset(v.ResetTime)}, true
}

func (c *client) kimi(ctx context.Context, account domain.APIAccount, _ time.Time) (domain.APIReport, error) {
	var host string
	switch account.Provider {
	case domain.ProviderKimi:
		host = "https://api.kimi.com"
	case domain.ProviderKimiIntl:
		host = "https://api.kimi.ai"
	default:
		return domain.APIReport{}, domain.ErrAccountInvalid
	}
	var reply struct {
		Usages map[string]kimiPool
		Usage  kimiCounts
		Limits []struct {
			Window struct {
				Duration int
				TimeUnit string
			}
			Detail kimiCounts
		}
		User struct{ Membership struct{ Level string } }
	}
	if err := c.get(ctx, host+"/coding/v1/usages", &reply); err != nil {
		return domain.APIReport{}, err
	}
	var r domain.APIReport
	if level := reply.User.Membership.Level; level != "LEVEL_UNSPECIFIED" {
		r.Plan = c.planLabel(level)
	}
	// The monthly Code share is already included in the monthly total.
	for _, period := range []struct{ id, label string }{{"limit_5h", "5h"}, {"limit_7d", "7d"}, {"limit_month_total", "monthly"}} {
		p := reply.Usages[period.id]
		if p.UsedRatio != nil {
			if *p.UsedRatio < 0 {
				return domain.APIReport{}, domain.ErrAccountResponse
			}
			r.Windows = append(r.Windows, domain.APIWindow{Label: period.label, Unit: "percent", RemainingPct: new(100 * (1 - min(1, *p.UsedRatio))), ResetMS: kimiReset(p.ResetTime)})
			continue
		}
		// Older API keys can report integer counters without ratio pools.
		var counts kimiCounts
		switch period.label {
		case "5h":
			for _, v := range reply.Limits {
				if (v.Window.TimeUnit == "TIME_UNIT_MINUTE" && v.Window.Duration == 300) || (v.Window.TimeUnit == "TIME_UNIT_HOUR" && v.Window.Duration == 5) {
					counts = v.Detail
					break
				}
			}
		case "7d":
			counts = reply.Usage
		}
		if w, ok := counts.quota(period.label); ok {
			r.Windows = append(r.Windows, w)
		}
	}
	if len(r.Windows) == 0 {
		return domain.APIReport{}, domain.ErrAccountResponse
	}
	return r, nil
}
