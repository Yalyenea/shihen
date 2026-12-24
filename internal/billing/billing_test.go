package billing

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"shihen/internal/domain"
)

type mockTransport func(*http.Request) (*http.Response, error)

func (f mockTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

const token = "example-nonsecret-token"

var now = time.Date(2026, 3, 1, 2, 0, 0, 0, time.FixedZone("GMT+8", 8*3600))

func response(code int, body string) (*http.Response, error) {
	return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}, nil
}

func TestDeepSeekBalances(t *testing.T) {
	a := domain.APIAccount{Provider: domain.ProviderDeepSeek}
	r, err := fetch(t.Context(), a, token, now, mockTransport(func(req *http.Request) (*http.Response, error) {
		if req.Method != "GET" || req.URL.String() != "https://api.deepseek.com/user/balance" || req.Header.Get("Authorization") != "Bearer "+token {
			t.Fatal("unexpected request")
		}
		return response(200, `{"balance_infos":[{"currency":"CNY","total_balance":"12.349890","granted_balance":"1","topped_up_balance":"11.349890"},{"currency":"USD","total_balance":"0"}]}`)
	}))
	if err != nil || len(r.Balances) != 2 || r.AtMS != now.UnixMilli() {
		t.Fatal(r, err)
	}
	b := r.Balances[0]
	if b.Currency != "CNY" || b.TotalMicros != 12349890 || *b.GrantedMicros != 1e6 || *b.ToppedUpMicros != 11349890 || r.Balances[1].TotalMicros != 0 || r.Balances[1].GrantedMicros != nil {
		t.Fatal(r)
	}
}

func TestOpenRouterKeyAndAccount(t *testing.T) {
	a := domain.APIAccount{Provider: domain.ProviderOpenRouter}
	for _, admin := range []bool{false, true} {
		r, err := fetch(t.Context(), a, token, now, mockTransport(func(req *http.Request) (*http.Response, error) {
			switch req.URL.String() {
			case "https://openrouter.ai/api/v1/key":
				return response(200, `{"data":{"usage_daily":0.0151019,"usage_weekly":2,"usage_monthly":2.4,"limit":10,"limit_remaining":7.6}}`)
			case "https://openrouter.ai/api/v1/credits":
				if !admin {
					return response(403, "")
				}
				return response(200, `{"data":{"total_credits":50,"total_usage":3.25}}`)
			}
			t.Fatal("unexpected request")
			return nil, nil
		}))
		if err != nil || *r.KeyLimitMicros != 10000000 || *r.KeyRemainingMicros != 7600000 || *r.DailyMicros != 15102 || *r.WeeklyMicros != 2e6 || *r.MonthlyMicros != 2400000 {
			t.Fatal(r, err)
		}
		if len(r.Days) != 1 || r.Days[0].StartMS != time.Date(2026, 2, 28, 0, 0, 0, 0, time.UTC).UnixMilli() || *r.Days[0].CostMicros != 15102 {
			t.Fatal(r)
		}
		if admin && (len(r.Balances) != 1 || r.Balances[0].TotalMicros != 46750000) || !admin && len(r.Balances) != 0 {
			t.Fatal("account credits mixed with key cap")
		}
	}
}

func TestOpenAIPagination(t *testing.T) {
	a := domain.APIAccount{Provider: domain.ProviderOpenAI, ProjectID: "proj_test"}
	start := time.Date(2026, 1, 30, 0, 0, 0, 0, time.UTC).Unix()
	calls := 0
	r, err := fetch(t.Context(), a, token, now, mockTransport(func(req *http.Request) (*http.Response, error) {
		q := req.URL.Query()
		calls++
		if req.URL.Host != "api.openai.com" || q.Get("project_ids") != a.ProjectID || q.Get("start_time") != fmt.Sprint(start) || q.Get("end_time") != fmt.Sprint(now.Unix()) || q.Get("bucket_width") != "1d" {
			t.Fatal("bad filter")
		}
		switch req.URL.Path {
		case "/v1/organization/usage/completions":
			if q.Get("group_by") != "model" {
				t.Fatal("missing group")
			}
			if q.Get("page") == "" {
				return response(200, fmt.Sprintf(`{"data":[{"start_time":%d,"results":[]}],"has_more":true,"next_page":"a+b="}`, start))
			}
			if q.Get("page") != "a+b=" {
				t.Fatal("bad cursor")
			}
			return response(200, fmt.Sprintf(`{"data":[{"start_time":%d,"results":[{"model":"gpt-example","input_tokens":20,"input_cached_tokens":10,"output_tokens":5,"num_model_requests":2}]}]}`, start+86400))
		case "/v1/organization/costs":
			if q.Has("group_by") || q.Has("page") {
				t.Fatal("leaked filters")
			}
			return response(200, fmt.Sprintf(`{"data":[{"start_time":%d,"results":[{"amount":{"currency":"usd","value":0.123456}},{"amount":{"currency":"usd","value":-0.023}}]}]}`, start+86400))
		}
		t.Fatal("wrong endpoint")
		return nil, nil
	}))
	if err != nil || calls != 3 || len(r.Days) != 30 || len(r.Days[1].Models) != 1 {
		t.Fatal(err, calls, r)
	}
	day := r.Days[1]
	if *day.CostMicros != 100456 || day.Models[0] != (domain.APIModelUsage{Model: "gpt-example", InputTokens: 20, OutputTokens: 5, CachedTokens: 10, Requests: 2}) || r.Days[0].CostMicros != nil || len(r.Balances) != 0 {
		t.Fatal(day)
	}
}

func TestSanitizedErrors(t *testing.T) {
	a := domain.APIAccount{Provider: domain.ProviderDeepSeek}
	for _, tc := range []struct {
		code int
		body string
		want error
	}{
		{0, token, domain.ErrAccountNetwork},
		{401, token, domain.ErrAccountAuth},
		{403, token, domain.ErrAccountForbidden},
		{429, token, domain.ErrAccountRateLimit},
		{307, token, domain.ErrAccountResponse},
		{200, `{"balance_infos":[{"currency":"USD","total_balance":"NaN"}]}`, domain.ErrAccountResponse},
		{200, `{"balance_infos":[]}`, domain.ErrAccountResponse},
		{200, token, domain.ErrAccountResponse},
	} {
		calls := 0
		_, err := fetch(t.Context(), a, token, now, mockTransport(func(req *http.Request) (*http.Response, error) {
			calls++
			if tc.code == 0 {
				return nil, errors.New(tc.body)
			}
			res, _ := response(tc.code, tc.body)
			res.Header.Set("Location", "https://other.example")
			return res, nil
		}))
		if calls != 1 || err != tc.want {
			t.Fatal(calls, tc.code, err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := fetch(ctx, a, token, now, mockTransport(func(req *http.Request) (*http.Response, error) {
		return nil, req.Context().Err()
	}))
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestOpenAIPartialReports(t *testing.T) {
	for _, body := range []string{
		`{"data":[],"has_more":true}`,
		`{"data":[],"has_more":true,"next_page":"loop"}`,
		`{"data":[{"start_time":0,"results":[]}]}`,
		`{"error":{"message":"invalid"}}`,
	} {
		calls := 0
		r, err := fetch(t.Context(), domain.APIAccount{Provider: domain.ProviderOpenAI}, token, now, mockTransport(func(req *http.Request) (*http.Response, error) {
			calls++
			if req.URL.Path == "/v1/organization/usage/completions" {
				return response(200, `{"data":[{"start_time":1772236800,"results":[{"model":"example","input_tokens":10,"output_tokens":1,"num_model_requests":1}]}]}`)
			}
			return response(200, body)
		}))
		if err != domain.ErrAccountResponse || r.AtMS != 0 || len(r.Days) != 0 || calls < 2 || calls > 3 {
			t.Fatal("returned incomplete usage", r, err, calls)
		}
	}
}

func TestFetchDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		_, err := fetch(t.Context(), domain.APIAccount{Provider: domain.ProviderDeepSeek}, token, now, mockTransport(func(r *http.Request) (*http.Response, error) {
			<-r.Context().Done()
			return nil, r.Context().Err()
		}))
		if !errors.Is(err, context.DeadlineExceeded) || time.Since(start) != 30*time.Second {
			t.Fatal(err, time.Since(start))
		}
	})
}
