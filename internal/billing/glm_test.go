package billing

import (
	"net/http"
	"testing"

	"shihen/internal/domain"
)

func quotaFixture(t *testing.T, provider, key, url, body string) (domain.APIReport, error) {
	t.Helper()
	return fetch(t.Context(), domain.APIAccount{Provider: provider}, key, now, mockTransport(func(req *http.Request) (*http.Response, error) {
		if req.Method != "GET" || req.URL.String() != url || req.Header.Get("Authorization") != "Bearer "+key {
			t.Fatal("unexpected provider, region or auth")
		}
		return response(200, body)
	}))
}

func TestGLMCodingQuotas(t *testing.T) {
	for id, host := range map[string]string{domain.ProviderGLM: "open.bigmodel.cn", domain.ProviderZAI: "api.z.ai"} {
		url := "https://" + host + "/api/monitor/usage/quota/limit"
		r, err := quotaFixture(t, id, token, url, `{"success":true,"code":200,"data":{"planName":"Pro","limits":[
 {"type":"CREDIT_LIMIT","unit":3,"number":5,"percentage":25,"currentValue":24,"usage":100,"remaining":76,"nextResetTime":1772305200000},
 {"type":"TOKENS_LIMIT","unit":6,"number":1,"percentage":0},
 {"type":"TIME_LIMIT","unit":5,"number":1,"percentage":25,"usage":20,"remaining":15},
 {"type":"UNRELATED","percentage":100}]}}`)
		if err != nil || r.Plan != "Pro" || len(r.Windows) != 3 {
			t.Fatal(err, r)
		}
		short, week, mcp := r.Windows[0], r.Windows[1], r.Windows[2]
		if short.Label != "5h" || short.Unit != "credits" || *short.RemainingPct != 76 || short.ResetMS != 1772305200000 || week.Label != "7d" || *week.RemainingPct != 100 || week.Limit != nil || mcp.Label != "MCP" || *mcp.Used != 5 {
			t.Fatal(r)
		}
	}
}

func TestCodingPlanNoInventedUsage(t *testing.T) {
	for _, tc := range []struct {
		provider, url, body string
	}{
		{domain.ProviderGLM, "https://open.bigmodel.cn/api/monitor/usage/quota/limit", `{"success":true,"code":200,"data":{"limits":[{"type":"TOKENS_LIMIT","unit":3,"number":5}]}}`},
		{domain.ProviderKimi, "https://api.kimi.com/coding/v1/usages", `{"usages":{"limit_month_code":{"used_ratio":0.5}}}`},
		{domain.ProviderMiniMax, "https://api.minimax.io/v1/token_plan/remains", `{"model_remains":[{"current_interval_total_count":0,"current_interval_usage_count":0}]}`},
	} {
		if _, err := quotaFixture(t, tc.provider, token, tc.url, tc.body); err != domain.ErrAccountResponse {
			t.Fatal(tc.provider, err)
		}
	}
}
