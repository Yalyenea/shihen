package billing

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"net/http"
	"regexp"
	"strings"
	"time"

	"shihen/internal/domain"
)

// Workspace IDs form exactly one DNS label. Managed Agents is currently
// available only in Beijing, independently of the public inference endpoint.
var bailianWorkspace = regexp.MustCompile(`^ws_[A-Za-z0-9_-]{1,60}$`)

type bailianMetric struct {
	Value *int64 `json:"value"`
	Unit  string `json:"unit"`
}

func (m bailianMetric) addTo(total *int64, unit string) bool {
	// The service distinguishes unknown values (null) from measured zero.
	if m.Unit != unit || m.Value == nil || *m.Value < 0 || *m.Value > math.MaxInt64-*total {
		return false
	}
	*total += *m.Value
	return true
}

type bailianModel struct {
	Name  string `json:"model_name"`
	Usage struct {
		Input  bailianMetric `json:"input_tokens"`
		Output bailianMetric `json:"output_tokens"`
		Cached bailianMetric `json:"cache_read_tokens"`
		Calls  bailianMetric `json:"call_count"`
	} `json:"usage"`
}

type bailianTrend struct {
	Data struct {
		Granularity string `json:"granularity"`
		Points      []struct {
			Start time.Time `json:"start_time"`
			End   time.Time `json:"end_time"`
			Usage struct {
				Models []bailianModel `json:"models"`
			} `json:"usage"`
		} `json:"points"`
		More *bool  `json:"has_more"`
		Next string `json:"next_page_token"`
	} `json:"data"`
}

// The service's daily granularity aligns to UTC+8. Request aligned hours and
// sum the model breakdowns into UTC days, excluding duplicate workspace totals
// and tool calls. No balance or monetary cost is reported by this endpoint.
func (c *client) bailian(ctx context.Context, a domain.APIAccount, now time.Time) (domain.APIReport, error) {
	if !bailianWorkspace.MatchString(a.ProjectID) || a.Endpoint != "" {
		return domain.APIReport{}, domain.ErrAccountInvalid
	}
	endpoint := "https://" + a.ProjectID + ".cn-beijing.maas.aliyuncs.com/api/v1/agentstudio/usage/trend"
	end := now.UTC().Truncate(time.Second)
	start := end.Truncate(24*time.Hour).AddDate(0, 0, 1-reportDays)
	query := map[string]any{
		"dimension": "workspace", "granularity": "hour", "page_size": 100,
		"time_range": map[string]time.Time{"start_time": start, "end_time": end},
	}
	days := make([]domain.APIDay, reportDays)
	for i := range days {
		days[i].StartMS = start.AddDate(0, 0, i).UnixMilli()
	}
	seen := map[string]bool{}
	last := start
	var modelIndex map[string]int
	var day *domain.APIDay
	for range reportDays {
		raw, err := json.Marshal(query)
		if err != nil {
			return domain.APIReport{}, domain.ErrAccountInvalid
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(raw))
		if err != nil {
			return domain.APIReport{}, domain.ErrAccountInvalid
		}
		req.Header.Set("Authorization", "Bearer "+c.key)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json")
		var page bailianTrend
		if err := c.request(req, &page); err != nil {
			return domain.APIReport{}, err
		}
		data := page.Data
		if data.Granularity != "hour" || data.Points == nil || data.More == nil {
			return domain.APIReport{}, domain.ErrAccountResponse
		}
		for _, p := range data.Points {
			if p.Start.Before(last) || !p.Start.Before(end) || !p.Start.Equal(p.Start.Truncate(time.Hour)) ||
				!p.End.Equal(p.Start.Add(time.Hour)) || p.Usage.Models == nil {
				return domain.APIReport{}, domain.ErrAccountResponse
			}
			last = p.End
			d := &days[p.Start.Sub(start)/(24*time.Hour)]
			if day != d {
				day = d
				modelIndex = make(map[string]int)
			}
			for _, m := range p.Usage.Models {
				if len(m.Name) > 256 || strings.ContainsAny(m.Name, "\r\n\t") || strings.Contains(m.Name, c.key) {
					return domain.APIReport{}, domain.ErrAccountResponse
				}
				if m.Name == "" {
					m.Name = "unknown"
				}
				i, ok := modelIndex[m.Name]
				if !ok {
					i = len(day.Models)
					modelIndex[m.Name] = i
					day.Models = append(day.Models, domain.APIModelUsage{Model: m.Name})
				}
				v := &day.Models[i]
				if !m.Usage.Input.addTo(&v.InputTokens, "tokens") || !m.Usage.Output.addTo(&v.OutputTokens, "tokens") ||
					!m.Usage.Cached.addTo(&v.CachedTokens, "tokens") || !m.Usage.Calls.addTo(&v.Requests, "count") ||
					*m.Usage.Cached.Value > *m.Usage.Input.Value {
					return domain.APIReport{}, domain.ErrAccountResponse
				}
			}
		}
		if !*data.More {
			return domain.APIReport{Days: days}, nil
		}
		if strings.TrimSpace(data.Next) == "" || len(data.Next) > 4096 || seen[data.Next] || strings.Contains(data.Next, c.key) {
			return domain.APIReport{}, domain.ErrAccountResponse
		}
		seen[data.Next] = true
		query["page_token"] = data.Next
	}
	return domain.APIReport{}, domain.ErrAccountResponse
}
