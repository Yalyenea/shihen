package billing

import (
	"net/http"
	"testing"

	"shihen/internal/domain"
)

func TestAnthropicAnalytics(t *testing.T) {
	calls := 0
	r, err := fetch(t.Context(), domain.APIAccount{Provider: domain.ProviderAnthropic}, token, now, mockTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		if req.Method != "GET" || req.URL.Scheme != "https" || req.URL.Host != "api.anthropic.com" || req.Header.Get("x-api-key") != token || req.Header.Get("authorization") != "" || req.Header.Get("anthropic-beta") != "analytics-usage-cost-2026-08-24" || req.Header.Get("anthropic-version") != "2026-10-21" {
			t.Fatal("incorrect Analytics endpoint or headers")
		}
		q := req.URL.Query()
		if q.Get("starting_at") != "2026-01-30T00:00:00Z" || q.Get("ending_at") != "2026-03-01T00:00:00Z" || q.Get("time_bucket_width") != "1d" {
			t.Fatal("incorrect UTC boundaries")
		}
		switch req.URL.Path {
		case "/v1/organizations/analytics/usage":
			if q.Get("group_by[]") != "model" {
				t.Fatal("model grouping absent")
			}
			if q.Get("page") == "" {
				return response(200, `{"data":[{"starting_at":"2026-02-27T00:00:00Z","group":{"model":"claude-example"},"usage":{"total_tokens":328,"cache_read_input_tokens":108,"uncached_input_tokens":100,"cache_creation":{"ephemeral_1h_input_tokens":55,"ephemeral_5m_input_tokens":35},"output_tokens":30,"requests":3}}],"has_more":true,"next_page":"first+/="}`)
			}
			if q.Get("page") != "first+/=" {
				t.Fatal("invalid usage cursor")
			}
			return response(200, `{"data":[{"starting_at":"2026-02-28T00:00:00+00:00","group":{"model":null},"usage":{"total_tokens":90,"cache_read_input_tokens":0,"output_tokens":5,"requests":1}}]}`)
		case "/v1/organizations/analytics/cost":
			if q.Has("group_by[]") {
				t.Fatal("cost grouping unexpectedly set")
			}
			if q.Get("page") == "" {
				return response(200, `{"data":[{"starting_at":"2026-02-27T00:00:00Z","cost":{"amount":"123.450056","list_amount":"900.00","currency":"USD"}}],"has_more":true,"next_page":"cost2"}`)
			}
			if q.Get("page") != "cost2" {
				t.Fatal("invalid cost cursor")
			}
			return response(200, `{"data":[{"starting_at":"2026-02-28T00:00:00Z","cost":{"amount":"0.000000","currency":"USD"}}]}`)
		default:
			t.Fatal("unexpected endpoint")
			return nil, nil
		}
	}))
	if err != nil || calls != 4 || len(r.Days) != 30 {
		t.Fatal(err, calls, r)
	}
	a, b := r.Days[28], r.Days[29]
	if a.Currency != "USD" || a.CostMicros == nil || *a.CostMicros != 1234501 || b.CostMicros == nil || *b.CostMicros != 0 || r.Days[0].CostMicros != nil {
		t.Fatal("invalid daily cost", a, b)
	}
	if len(a.Models) != 1 || a.Models[0] != (domain.APIModelUsage{Model: "claude-example", InputTokens: 298, CachedTokens: 108, OutputTokens: 30, Requests: 3}) || len(b.Models) != 1 || b.Models[0].Model != "unknown" {
		t.Fatal("invalid daily tokens", a, b)
	}
}

func TestAnthropicPartialReportRejected(t *testing.T) {
	for _, body := range []string{
		`{"data":[],"has_more":true,"next_page":"loop"}`,
		`{"data":[{"starting_at":"2026-02-28T01:00:00Z","cost":{"amount":"1","currency":"USD"}}]}`,
		`{"data":[{"starting_at":"2026-02-28T00:00:00Z","cost":{"amount":"1","currency":"CNY"}}]}`,
		`{"data":[{"starting_at":"2026-02-28T00:00:00Z","cost":{"amount":null,"currency":"USD"}}]}`,
	} {
		calls := 0
		r, err := fetch(t.Context(), domain.APIAccount{Provider: domain.ProviderAnthropic}, token, now, mockTransport(func(req *http.Request) (*http.Response, error) {
			calls++
			if req.URL.Path == "/v1/organizations/analytics/usage" {
				return response(200, `{"data":[]}`)
			}
			return response(200, body)
		}))
		if err != domain.ErrAccountResponse || calls < 2 || calls > 3 || len(r.Days) != 0 {
			t.Fatal("partial report", calls, err, r)
		}
	}
}
