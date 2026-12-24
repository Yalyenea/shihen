package billing

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"time"

	"shihen/internal/domain"
)

// Analytics returns flat UTC rows. Group usage by model but request only one
// organization-wide cost per day, including non-token charges.
type anthropicRow struct {
	Start time.Time `json:"starting_at"`
	Group struct {
		Model string `json:"model"`
	} `json:"group"`
	Usage *struct {
		Total    *int64 `json:"total_tokens"`
		Cached   *int64 `json:"cache_read_input_tokens"`
		Output   *int64 `json:"output_tokens"`
		Requests int64  `json:"requests"`
	} `json:"usage"`
	Cost *struct {
		Amount   *micros `json:"amount"`
		Currency string  `json:"currency"`
	} `json:"cost"`
}

func (c *client) anthropic(ctx context.Context, _ domain.APIAccount, now time.Time) (domain.APIReport, error) {
	// Both bounds are rounded down by the API. Use tomorrow's exclusive
	// midnight so that today's partial data is included.
	end := now.UTC().Truncate(24*time.Hour).AddDate(0, 0, 1)
	start := end.AddDate(0, 0, -reportDays)
	days := make([]domain.APIDay, reportDays)
	for i := range days {
		days[i] = domain.APIDay{StartMS: start.AddDate(0, 0, i).UnixMilli(), Currency: "USD"}
	}
	for _, path := range []string{"usage", "cost"} {
		if err := c.anthropicPages(ctx, path, start, end, days); err != nil {
			return domain.APIReport{}, err
		}
	}
	return domain.APIReport{Days: days}, nil
}

func (c *client) anthropicPages(ctx context.Context, path string, start, end time.Time, days []domain.APIDay) error {
	q := url.Values{
		"starting_at":       {start.Format(time.RFC3339)},
		"ending_at":         {end.Format(time.RFC3339)},
		"time_bucket_width": {"1d"},
		"order_by":          {"time"},
		"limit":             {"1000"},
	}
	if path == "usage" {
		q.Set("group_by[]", "model")
	}
	seen := make(map[string]bool)
	for range reportDays {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.anthropic.com/v1/organizations/analytics/"+path+"?"+q.Encode(), nil)
		if err != nil {
			return domain.ErrAccountNetwork
		}
		req.Header.Set("x-api-key", c.key)
		req.Header.Set("anthropic-version", "2026-10-21")
		req.Header.Set("anthropic-beta", "analytics-usage-cost-2026-08-24")
		req.Header.Set("Accept", "application/json")
		req.Header.Set("User-Agent", "Shihen")
		var page struct {
			Data []anthropicRow `json:"data"`
			More bool           `json:"has_more"`
			Next string         `json:"next_page"`
		}
		if err := c.request(req, &page); err != nil {
			return err
		}
		if page.Data == nil {
			return domain.ErrAccountResponse
		}
		for _, row := range page.Data {
			if row.Start.Before(start) || !row.Start.Before(end) || !row.Start.Equal(row.Start.Truncate(24*time.Hour)) {
				return domain.ErrAccountResponse
			}
			day := &days[row.Start.Sub(start)/(24*time.Hour)]
			if path == "cost" {
				v := row.Cost
				if v == nil || v.Amount == nil || !strings.EqualFold(v.Currency, "USD") || day.CostMicros != nil {
					return domain.ErrAccountResponse
				}
				// amount is in fractional cents, already scaled by 1e6 by micros.
				amount := int64(*v.Amount)
				if amount < 0 {
					amount -= 50
				} else {
					amount += 50
				}
				day.CostMicros = new(amount / 100)
				continue
			}
			v := row.Usage
			if v == nil || v.Total == nil || v.Cached == nil || v.Output == nil || *v.Output < 0 || *v.Total < *v.Output || *v.Cached < 0 || *v.Cached > *v.Total-*v.Output || v.Requests < 0 {
				return domain.ErrAccountResponse
			}
			model := row.Group.Model
			if len(model) > 256 || strings.ContainsAny(model, "\r\n\t") || strings.Contains(model, c.key) {
				return domain.ErrAccountResponse
			}
			if model == "" {
				model = "unknown"
			}
			// Total includes cached inputs, cache creation, and generated tokens.
			day.Models = append(day.Models, domain.APIModelUsage{
				Model: model, InputTokens: *v.Total - *v.Output, OutputTokens: *v.Output,
				CachedTokens: *v.Cached, Requests: v.Requests,
			})
		}
		if !page.More {
			return nil
		}
		if page.Next == "" || len(page.Next) > 4096 || seen[page.Next] || strings.Contains(page.Next, c.key) {
			return domain.ErrAccountResponse
		}
		seen[page.Next] = true
		q.Set("page", page.Next)
	}
	return domain.ErrAccountResponse
}
