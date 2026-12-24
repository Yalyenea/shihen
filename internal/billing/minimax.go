package billing

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"

	"shihen/internal/domain"
)

type miniMaxQuota struct {
	Model         string      `json:"model_name"`
	Start         int64       `json:"start_time"`
	End           int64       `json:"end_time"`
	WeeklyEnd     int64       `json:"weekly_end_time"`
	Total         json.Number `json:"current_interval_total_count"`
	Count         json.Number `json:"current_interval_usage_count"`
	Percent       json.Number `json:"current_interval_remaining_percent"`
	WeeklyTotal   json.Number `json:"current_weekly_total_count"`
	WeeklyCount   json.Number `json:"current_weekly_usage_count"`
	WeeklyPercent json.Number `json:"current_weekly_remaining_percent"`
	WeeklyStatus  int         `json:"current_weekly_status"`
	Status        int         `json:"current_interval_status"`
}

func miniMaxWindow(label string, end int64, cap, count, percent json.Number) (domain.APIWindow, bool) {
	w := domain.APIWindow{Label: label, ResetMS: end, Unit: "percent"}
	pct, err := percent.Float64()
	if percent != "" {
		if err != nil || pct < 0 || pct > 100 {
			return domain.APIWindow{}, false
		}
		w.RemainingPct = &pct
	}
	limit, e1 := cap.Int64()
	n, e2 := count.Int64()
	if e1 != nil || e2 != nil || limit <= 0 || n < 0 || n > limit {
		return w, w.RemainingPct != nil
	}
	// MiniMax's legacy usage_count is remaining. Newer servers sometimes
	// send consumed counts. Trust the explicit percentage when supplied.
	left := float64(n)
	reported := left / float64(limit) * 100
	if w.RemainingPct == nil {
		w.RemainingPct = &reported
	} else {
		asLeft, asUsed := math.Abs(pct-reported), math.Abs(pct-(100-reported))
		if min(asLeft, asUsed) > 1 {
			return w, true
		}
		if asUsed < asLeft {
			left = float64(limit - n)
		}
	}
	w.Unit = "requests"
	w.Limit = new(float64(limit))
	w.Remaining = &left
	w.Used = new(float64(limit) - left)
	return w, true
}

func (c *client) miniMax(ctx context.Context, account domain.APIAccount, _ time.Time) (domain.APIReport, error) {
	var host, currency string
	switch account.Provider {
	case domain.ProviderMiniMaxCN:
		host, currency = "https://api.minimaxi.com", "CNY"
	case domain.ProviderMiniMax:
		host, currency = "https://api.minimax.io", "USD"
	default:
		return domain.APIReport{}, domain.ErrAccountInvalid
	}
	var reply struct {
		Base struct {
			Code int `json:"status_code"`
		} `json:"base_resp"`
		Plan      string         `json:"current_subscribe_title"`
		Quotas    []miniMaxQuota `json:"model_remains"`
		Available *micros        `json:"available_amount"`
	}
	// MiniMax's official CLI selects a different endpoint for pay-as-you-go keys.
	balance := strings.HasPrefix(c.key, "sk-api-")
	path := "/v1/token_plan/remains"
	if balance {
		path = "/account/query_balance"
	}
	if err := c.get(ctx, host+path, &reply); err != nil {
		return domain.APIReport{}, err
	}
	switch reply.Base.Code {
	case 0:
	case 1004, 2049:
		return domain.APIReport{}, domain.ErrAccountAuth
	default:
		return domain.APIReport{}, domain.ErrAccountResponse
	}
	if balance {
		if reply.Available == nil {
			return domain.APIReport{}, domain.ErrAccountResponse
		}
		return domain.APIReport{Balances: []domain.APIBalance{{Currency: currency, TotalMicros: int64(*reply.Available)}}}, nil
	}
	r := domain.APIReport{Plan: c.planLabel(reply.Plan)}
	for _, q := range reply.Quotas {
		model := c.planLabel(q.Model)
		period := "rolling"
		if span := q.End - q.Start; q.Start > 0 && span > 0 && span%3600000 == 0 {
			period = fmt.Sprintf("%dh", span/3600000)
		}
		label := func(p string) string {
			if model != "" {
				return model + " · " + p
			}
			return p
		}
		if w, ok := miniMaxWindow(label(period), q.End, q.Total, q.Count, q.Percent); ok && q.Status != 3 {
			r.Windows = append(r.Windows, w)
		}
		if w, ok := miniMaxWindow(label("7d"), q.WeeklyEnd, q.WeeklyTotal, q.WeeklyCount, q.WeeklyPercent); ok && q.WeeklyStatus != 3 {
			r.Windows = append(r.Windows, w)
		}
	}
	if len(r.Windows) == 0 {
		return domain.APIReport{}, domain.ErrAccountResponse
	}
	return r, nil
}
