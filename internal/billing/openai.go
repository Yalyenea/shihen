package billing

import (
	"context"
	"math"
	"net/url"
	"strconv"
	"strings"
	"time"

	"shihen/internal/domain"
)

const reportDays = 30

type completion struct {
	Model    string `json:"model"`
	Input    *int64 `json:"input_tokens"`
	Cached   int64  `json:"input_cached_tokens"`
	Output   *int64 `json:"output_tokens"`
	Requests *int64 `json:"num_model_requests"`
}

type charge struct {
	Amount struct {
		Currency string  `json:"currency"`
		Value    *micros `json:"value"`
	} `json:"amount"`
}

type bucket[T any] struct {
	Start   int64 `json:"start_time"`
	Results []T   `json:"results"`
}

// Both endpoints return daily buckets. Never publish a partial response when
// pagination fails, and keep every filter unchanged when following the cursor.
func openAIPages[T any](ctx context.Context, c *client, path, project string, now time.Time, consume func(int, T) error) error {
	const day = int64(86400)
	start := now.UTC().Truncate(24*time.Hour).AddDate(0, 0, 1-reportDays).Unix()
	q := url.Values{
		"start_time":   {strconv.FormatInt(start, 10)},
		"end_time":     {strconv.FormatInt(now.Unix(), 10)},
		"bucket_width": {"1d"},
		"limit":        {strconv.Itoa(reportDays)},
	}
	if project != "" {
		q.Set("project_ids", project)
	}
	if path == "usage/completions" {
		q.Set("group_by", "model")
	}
	seen := map[string]bool{}
	for range reportDays {
		var page struct {
			Data []bucket[T] `json:"data"`
			More bool        `json:"has_more"`
			Next string      `json:"next_page"`
		}
		if err := c.get(ctx, "https://api.openai.com/v1/organization/"+path+"?"+q.Encode(), &page); err != nil {
			return err
		}
		if page.Data == nil {
			return domain.ErrAccountResponse
		}
		for _, b := range page.Data {
			if b.Start < start || b.Start >= now.Unix() || b.Start%day != 0 || b.Results == nil {
				return domain.ErrAccountResponse
			}
			index := int((b.Start - start) / day)
			for _, r := range b.Results {
				if err := consume(index, r); err != nil {
					return err
				}
			}
		}
		if !page.More {
			return nil
		}
		if page.Next == "" || seen[page.Next] || len(page.Next) > 4096 || strings.Contains(page.Next, c.key) {
			return domain.ErrAccountResponse
		}
		seen[page.Next] = true
		q.Set("page", page.Next)
	}
	return domain.ErrAccountResponse
}

func (c *client) openAI(ctx context.Context, project string, now time.Time) (domain.APIReport, error) {
	days := make([]domain.APIDay, reportDays)
	start := now.UTC().Truncate(24*time.Hour).AddDate(0, 0, 1-reportDays)
	for i := range days {
		days[i].StartMS = start.AddDate(0, 0, i).UnixMilli()
		days[i].Currency = "USD"
	}
	err := openAIPages(ctx, c, "usage/completions", project, now, func(i int, v completion) error {
		if v.Input == nil || v.Output == nil || v.Requests == nil || *v.Input < 0 || *v.Output < 0 || *v.Requests < 0 || v.Cached < 0 || v.Cached > *v.Input {
			return domain.ErrAccountResponse
		}
		if len(v.Model) > 256 || strings.ContainsAny(v.Model, "\r\n\t") || strings.Contains(v.Model, c.key) {
			return domain.ErrAccountResponse
		}
		if v.Model == "" {
			v.Model = "unknown"
		}
		days[i].Models = append(days[i].Models, domain.APIModelUsage{
			Model: v.Model, Requests: *v.Requests,
			InputTokens: *v.Input, OutputTokens: *v.Output, CachedTokens: v.Cached,
		})
		return nil
	})
	if err != nil {
		return domain.APIReport{}, err
	}
	err = openAIPages(ctx, c, "costs", project, now, func(i int, v charge) error {
		if v.Amount.Value == nil || !strings.EqualFold(v.Amount.Currency, "USD") {
			return domain.ErrAccountResponse
		}
		if days[i].CostMicros == nil {
			days[i].CostMicros = new(int64)
		}
		total, amount := *days[i].CostMicros, int64(*v.Amount.Value)
		if amount > 0 && total > math.MaxInt64-amount || amount < 0 && total < math.MinInt64-amount {
			return domain.ErrAccountResponse
		}
		*days[i].CostMicros += amount
		return nil
	})
	if err != nil {
		return domain.APIReport{}, err
	}
	return domain.APIReport{Days: days}, nil
}
