package billing

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"shihen/internal/domain"
)

func (c *client) openCode(ctx context.Context, account domain.APIAccount, now time.Time) (domain.APIReport, error) {
	switch account.Provider {
	case domain.ProviderOpenCodeGo:
		return c.openCodeGo(ctx)
	case domain.ProviderOpenCodeZen:
		return c.openCodeZen(ctx, now)
	default:
		return domain.APIReport{}, domain.ErrAccountInvalid
	}
}

func (c *client) openCodeGo(ctx context.Context) (domain.APIReport, error) {
	var reply struct {
		Usage map[string]struct {
			Percent *int      `json:"percent"`
			Reset   time.Time `json:"resetsAt"`
		} `json:"usage"`
	}
	if err := c.get(ctx, "https://opencode.ai/inference/go/v1/usage", &reply); err != nil {
		return domain.APIReport{}, err
	}
	var report domain.APIReport
	for _, name := range []string{"rolling", "weekly", "monthly"} {
		m := reply.Usage[name]
		if m.Percent == nil || *m.Percent < 0 || *m.Percent > 100 || m.Reset.IsZero() {
			return domain.APIReport{}, domain.ErrAccountResponse
		}
		if name == "rolling" {
			name = "5h"
		}
		report.Windows = append(report.Windows, domain.APIWindow{
			Label: name, Unit: "percent", RemainingPct: new(float64(100 - *m.Percent)), ResetMS: m.Reset.UnixMilli(),
		})
	}
	return report, nil
}

func (c *client) openCodeZen(ctx context.Context, now time.Time) (domain.APIReport, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://opencode.ai/console/api/v2/usage/export?range=30d", nil)
	if err != nil {
		return domain.APIReport{}, domain.ErrAccountNetwork
	}
	req.Header.Set("Authorization", "Bearer "+c.key)
	req.Header.Set("Accept", "text/csv")
	var report domain.APIReport
	raw, err := c.raw(req)
	if err == nil {
		report.Days, err = c.openCodeDays(raw, now)
	}
	if err != nil && err != domain.ErrAccountForbidden {
		return domain.APIReport{}, err
	}

	// usage:read and billing:read are independent. Do not mistake a workspace
	// credit line (availableMicroCents) for a prepaid balance.
	var status struct {
		Balance json.Number `json:"balanceMicroCents"`
	}
	err = c.get(ctx, "https://opencode.ai/console/api/billing/status", &status)
	if err != nil {
		// The optional console billing endpoint is not part of v2. A valid
		// usage export remains useful if billing access is unavailable.
		if len(report.Days) > 0 && (err == domain.ErrAccountForbidden || err == domain.ErrAccountAuth || err == domain.ErrAccountResponse) {
			return report, nil
		}
		return domain.APIReport{}, err
	}
	amount, err := status.Balance.Int64()
	if err != nil {
		if len(report.Days) > 0 {
			return report, nil
		}
		return domain.APIReport{}, domain.ErrAccountResponse
	}
	report.Balances = []domain.APIBalance{{Currency: "USD", TotalMicros: openCodeMicros(amount)}}
	return report, nil
}

// Convert micro-cents to micro-dollars after adding all rows for the day.
func openCodeMicros(n int64) int64 {
	return n/100 + int64(math.Round(float64(n%100)/100))
}

func (c *client) openCodeDays(raw []byte, now time.Time) ([]domain.APIDay, error) {
	reader := csv.NewReader(bytes.NewReader(raw))
	reader.ReuseRecord = true
	header, err := reader.Read()
	if err != nil {
		return nil, domain.ErrAccountResponse
	}
	cols := make(map[string]int, len(header))
	for i, h := range header {
		if _, ok := cols[h]; ok {
			return nil, domain.ErrAccountResponse
		}
		cols[h] = i
	}
	for _, name := range []string{"day", "model", "requests", "input_tokens", "output_tokens", "cache_read_tokens", "cache_write_5m_tokens", "cache_write_1h_tokens", "cost_micro_cents"} {
		if _, ok := cols[name]; !ok {
			return nil, domain.ErrAccountResponse
		}
	}
	const count = 30
	start := now.UTC().Truncate(24*time.Hour).AddDate(0, 0, 1-count)
	days := make([]domain.APIDay, count)
	var costs [count]int64
	type modelDay struct {
		day   int
		model string
	}
	byModel := make(map[modelDay]int)
	for i := range days {
		days[i].StartMS = start.AddDate(0, 0, i).UnixMilli()
		days[i].Currency = "USD"
	}
	for {
		row, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, domain.ErrAccountResponse
		}
		day, err := time.Parse(time.DateOnly, row[cols["day"]])
		i := int(day.Sub(start) / (24 * time.Hour))
		if err != nil || i < 0 || i >= count {
			return nil, domain.ErrAccountResponse
		}
		model := row[cols["model"]]
		if len(model) == 0 || len(model) > 256 || strings.ContainsAny(model, "\r\n\t") || strings.Contains(model, c.key) {
			return nil, domain.ErrAccountResponse
		}
		// An export row contains a member ID and email too. Clone the model
		// string to avoid keeping the whole CSV row alive in account snapshots.
		key := modelDay{i, model}
		pos, ok := byModel[key]
		if !ok {
			pos = len(days[i].Models)
			key.model = strings.Clone(model)
			byModel[key] = pos
			days[i].Models = append(days[i].Models, domain.APIModelUsage{Model: key.model})
		}
		usage := &days[i].Models[pos]
		// The export reports uncached input and each cache category separately.
		add := func(name string, targets ...*int64) bool {
			n, err := strconv.ParseInt(row[cols[name]], 10, 64)
			if err != nil || n < 0 {
				return false
			}
			for _, target := range targets {
				if n > math.MaxInt64-*target {
					return false
				}
				*target += n
			}
			return true
		}
		if !add("requests", &usage.Requests) || !add("input_tokens", &usage.InputTokens) ||
			!add("output_tokens", &usage.OutputTokens) || !add("cache_read_tokens", &usage.InputTokens, &usage.CachedTokens) ||
			!add("cache_write_5m_tokens", &usage.InputTokens) || !add("cache_write_1h_tokens", &usage.InputTokens) ||
			!add("cost_micro_cents", &costs[i]) {
			return nil, domain.ErrAccountResponse
		}
	}
	for i := range days {
		days[i].CostMicros = new(openCodeMicros(costs[i]))
	}
	return days, nil
}
