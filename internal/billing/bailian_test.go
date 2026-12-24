package billing

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"shihen/internal/domain"
)

func bailianHour(hour int) string {
	return fmt.Sprintf(`{
	 "start_time":"2026-02-28T%02d:00:00+08:00","end_time":"2026-02-28T%02d:00:00+08:00",
	 "usage":{"total":{"model_call_count":{"value":2,"unit":"count"}},
	 "models":[{"model_name":"qwen-plus","usage":{
	 "input_tokens":{"value":20,"unit":"tokens"},"output_tokens":{"value":7,"unit":"tokens"},
	 "cache_read_tokens":{"value":13,"unit":"tokens"},"cache_creation_tokens":{"value":5,"unit":"tokens"},
	 "call_count":{"value":2,"unit":"count"}}}]}}`, hour, hour+1)
}

func TestBailianManagedAgents(t *testing.T) {
	a := domain.APIAccount{Provider: domain.ProviderBailian, ProjectID: "ws_demo"}
	calls := 0
	r, err := fetch(t.Context(), a, token, now, mockTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		if req.URL.String() != "https://ws_demo.cn-beijing.maas.aliyuncs.com/api/v1/agentstudio/usage/trend" ||
			req.Method != "POST" || req.Header.Get("Authorization") != "Bearer "+token || req.Header.Get("Content-Type") != "application/json" {
			t.Fatal("unexpected workspace URL or authentication")
		}
		var query struct {
			Dimension, Granularity string
			Range                  map[string]string `json:"time_range"`
			PageSize               int               `json:"page_size"`
			Cursor                 string            `json:"page_token"`
		}
		if err := json.NewDecoder(req.Body).Decode(&query); err != nil {
			t.Fatal(err)
		}
		if query.Dimension != "workspace" || query.Granularity != "hour" || query.PageSize != 100 ||
			query.Range["start_time"] != "2026-01-30T00:00:00Z" || query.Range["end_time"] != "2026-02-28T18:00:00Z" {
			t.Fatal(query)
		}
		if calls == 1 && query.Cursor == "" {
			return response(200, `{"data":{"granularity":"hour","points":[`+bailianHour(7)+","+bailianHour(8)+`],"has_more":true,"next_page_token":"next+/="}}`)
		}
		if calls != 2 || query.Cursor != "next+/=" {
			t.Fatal("unexpected pagination")
		}
		return response(200, `{"data":{"granularity":"hour","points":[`+bailianHour(10)+`],"has_more":false,"next_page_token":null}}`)
	}))
	if err != nil || calls != 2 || len(r.Days) != 30 || len(r.Balances) != 0 {
		t.Fatal(err, calls, r)
	}
	yesterday, today := r.Days[28], r.Days[29]
	if len(yesterday.Models) != 1 || yesterday.Models[0].InputTokens != 20 || len(today.Models) != 1 ||
		today.StartMS != now.UTC().Truncate(24*time.Hour).UnixMilli() || today.CostMicros != nil ||
		today.Models[0] != (domain.APIModelUsage{Model: "qwen-plus", InputTokens: 40, OutputTokens: 14, CachedTokens: 26, Requests: 4}) {
		t.Fatal("incorrect grouping across UTC midnight or pages", yesterday, today)
	}
}

func TestBailianInvalidWorkspace(t *testing.T) {
	for _, id := range []string{"", "ws_", "ws_example.com", "ws_example@other", "ws_example/", "ws_example#fragment"} {
		_, err := fetch(t.Context(), domain.APIAccount{Provider: domain.ProviderBailian, ProjectID: id}, token, now, mockTransport(func(*http.Request) (*http.Response, error) {
			t.Fatal("request sent with invalid workspace ID")
			return nil, nil
		}))
		if err != domain.ErrAccountInvalid {
			t.Fatal(id, err)
		}
	}
}

func TestBailianInvalidReport(t *testing.T) {
	point := bailianHour(8)
	for _, body := range []string{
		`{"data":{"granularity":"hour","points":[],"has_more":true,"next_page_token":"loop"}}`,
		`{"data":{"granularity":"hour","points":[` + point + "," + point + `],"has_more":false}}`,
		`{"data":{"granularity":"hour","points":[` + strings.Replace(point, "20,", "null,", 1) + `],"has_more":false}}`,
		`{"data":{"granularity":"hour","points":[` + strings.Replace(point, "qwen-plus", token, 1) + `],"has_more":false}}`,
	} {
		r, err := fetch(t.Context(), domain.APIAccount{Provider: domain.ProviderBailian, ProjectID: "ws_demo"}, token, now, mockTransport(func(*http.Request) (*http.Response, error) { return response(200, body) }))
		if err != domain.ErrAccountResponse || len(r.Days) > 0 {
			t.Fatal("partial or invalid data accepted", err)
		}
	}
}
