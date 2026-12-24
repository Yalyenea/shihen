package billing

import (
	"context"
	"fmt"
	"strings"
	"time"

	"shihen/internal/domain"
)

func (c *client) planLabel(value string) string {
	value = strings.TrimSpace(value)
	if len(value) > 96 || strings.ContainsAny(value, "\r\n\t") || strings.Contains(value, c.key) {
		return ""
	}
	return value
}

func (c *client) glm(ctx context.Context, account domain.APIAccount, now time.Time) (domain.APIReport, error) {
	var host string
	switch account.Provider {
	case domain.ProviderGLM:
		host = "https://open.bigmodel.cn"
	case domain.ProviderZAI:
		host = "https://api.z.ai"
	default:
		return domain.APIReport{}, domain.ErrAccountInvalid
	}
	var reply struct {
		Success bool
		Code    int
		Data    struct {
			PlanName, PackageName, Level string
			Limits                       []struct {
				Type                                       string
				Unit, Number                               int
				Usage, CurrentValue, Remaining, Percentage *float64
				NextResetTime                              int64
			}
		}
	}
	if err := c.get(ctx, host+"/api/monitor/usage/quota/limit", &reply); err != nil {
		return domain.APIReport{}, err
	}
	if reply.Code == 401 {
		return domain.APIReport{}, domain.ErrAccountAuth
	}
	if reply.Code == 403 {
		return domain.APIReport{}, domain.ErrAccountForbidden
	}
	if reply.Code != 200 || !reply.Success {
		return domain.APIReport{}, domain.ErrAccountResponse
	}
	var r domain.APIReport
	for _, v := range []string{reply.Data.PlanName, reply.Data.PackageName, reply.Data.Level} {
		if r.Plan = c.planLabel(v); r.Plan != "" {
			break
		}
	}
	for _, q := range reply.Data.Limits {
		var w domain.APIWindow
		switch q.Type {
		case "CREDIT_LIMIT", "TOKENS_LIMIT":
			w.Unit = "credits"
			if q.Type == "TOKENS_LIMIT" {
				w.Unit = "tokens"
			}
			if q.Number <= 0 || q.Number > 10080 {
				continue
			}
			switch q.Unit {
			case 1:
				w.Label = fmt.Sprintf("%dd", q.Number)
			case 3:
				w.Label = fmt.Sprintf("%dh", q.Number)
			case 5:
				w.Label = fmt.Sprintf("%dm", q.Number)
			case 6:
				w.Label = fmt.Sprintf("%dd", q.Number*7)
			default:
				continue
			}
		case "TIME_LIMIT":
			w.Unit = "requests"
			w.Label = "MCP"
		default:
			continue
		}
		// GLM calls the cap 'usage'. Counts are more precise than the rounded percentage.
		if q.Usage != nil && *q.Usage > 0 && (q.Remaining != nil || q.CurrentValue != nil) {
			limit := *q.Usage
			left := limit
			if q.Remaining != nil {
				left = *q.Remaining
			}
			if q.CurrentValue != nil {
				left = min(left, limit-*q.CurrentValue)
			}
			if left < 0 || left > limit {
				return domain.APIReport{}, domain.ErrAccountResponse
			}
			w.Limit = q.Usage
			w.Remaining = &left
			w.Used = new(limit - left)
			w.RemainingPct = new(left / limit * 100)
		} else if q.Percentage != nil && *q.Percentage >= 0 && *q.Percentage <= 100 {
			w.RemainingPct = new(100 - *q.Percentage)
			w.Unit = "percent"
		} else {
			return domain.APIReport{}, domain.ErrAccountResponse
		}
		if q.NextResetTime > now.UnixMilli() && (w.Label != "5h" || q.NextResetTime <= now.Add(5*time.Hour+time.Minute).UnixMilli()) {
			w.ResetMS = q.NextResetTime
		}
		r.Windows = append(r.Windows, w)
	}
	if len(r.Windows) == 0 {
		return domain.APIReport{}, domain.ErrAccountResponse
	}
	return r, nil
}
