package billing

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"shihen/internal/domain"
)

func TestOpenCodeGo(t *testing.T) {
	const body = `{"usage":{
 "rolling":{"status":"ok","percent":0,"resetsAt":"2026-02-28T21:00:00.123Z"},
 "weekly":{"status":"rate-limited","percent":100,"resetsAt":"2026-03-02T00:00:00Z"},
 "monthly":{"status":"ok","percent":34,"resetsAt":"2026-03-10T00:00:00Z"}}}`
	for _, test := range []struct {
		body  string
		valid bool
	}{
		{body, true},
		{strings.Replace(body, "100", "101", 1), false},
		{strings.Replace(body, `"percent":0,`, "", 1), false},
		{strings.Replace(body, "00.123Z", "invalid", 1), false},
	} {
		c := client{key: token, http: http.Client{Transport: mockTransport(func(req *http.Request) (*http.Response, error) {
			if req.URL.String() != "https://opencode.ai/inference/go/v1/usage" || req.Header.Get("Authorization") != "Bearer "+token {
				t.Fatal("wrong Go API request")
			}
			return response(200, test.body)
		})}}
		r, err := c.openCode(t.Context(), domain.APIAccount{Provider: domain.ProviderOpenCodeGo}, now)
		if !test.valid {
			if err != domain.ErrAccountResponse || len(r.Windows) != 0 {
				t.Fatal(r, err)
			}
			continue
		}
		w := r.Windows
		if err != nil || len(w) != 3 || w[0].Label != "5h" || w[1].Label != "weekly" || w[2].Label != "monthly" ||
			*w[0].RemainingPct != 100 || *w[1].RemainingPct != 0 || *w[2].RemainingPct != 66 || w[0].ResetMS != time.Date(2026, 2, 28, 21, 0, 0, 123000000, time.UTC).UnixMilli() {
			t.Fatal(r, err)
		}
	}
}

const exportHeader = "day,user_type,user_id,user_name,provider,model,requests,input_tokens,output_tokens,cache_read_tokens,cache_write_5m_tokens,cache_write_1h_tokens,cost_micro_cents,cost_usd\r\n"
const exportRows = exportHeader +
	"2026-02-28,member,person,private@example.com,opencode,example,5,11,10,12,13,14,1025,0.00001025\r\n" +
	"2026-02-28,service_account,s1,\"CI, tests\",opencode,example,3,2,11,9,1,2,225,0.00000225\r\n" +
	"2026-02-27,member,p2,private@example.com,opencode,example,3,10,12,3,5,0,1512334800,15.123348\r\n"

func TestOpenCodeZen(t *testing.T) {
	for _, tc := range []struct {
		usage, credit int
		status        string
		err           error
	}{
		{200, 200, `{"balanceMicroCents":"4250000000","availableMicroCents":"9050000000"}`, nil},
		{403, 200, `{"balanceMicroCents":"4250000000"}`, nil},
		{403, 403, "", domain.ErrAccountForbidden},
		{200, 403, "", nil},
		{200, 401, "", nil},
		{200, 404, "", nil},
		{200, 200, `{"balance":100}`, nil},
	} {
		c := client{key: token, http: http.Client{Transport: mockTransport(func(req *http.Request) (*http.Response, error) {
			if req.Header.Get("Authorization") != "Bearer "+token {
				t.Fatal("bad key")
			}
			switch req.URL.String() {
			case "https://opencode.ai/console/api/v2/usage/export?range=30d":
				if req.Header.Get("Accept") != "text/csv" {
					t.Fatal("expected CSV")
				}
				return response(tc.usage, exportRows)
			case "https://opencode.ai/console/api/billing/status":
				return response(tc.credit, tc.status)
			}
			t.Fatal("unexpected endpoint")
			return nil, nil
		})}}
		r, err := c.openCode(t.Context(), domain.APIAccount{Provider: domain.ProviderOpenCodeZen}, now)
		if err != tc.err {
			t.Fatal(tc, err)
		}
		if tc.usage == 200 {
			if len(r.Days) != 30 || *r.Days[28].CostMicros != 15123348 || *r.Days[29].CostMicros != 13 || len(r.Days[29].Models) != 1 {
				t.Fatal("bad UTC rollup", r)
			}
			if r.Days[29].Models[0] != (domain.APIModelUsage{Model: "example", Requests: 8, InputTokens: 64, OutputTokens: 21, CachedTokens: 21}) {
				t.Fatal(r.Days[29])
			}
			if raw, _ := json.Marshal(r); strings.Contains(string(raw), "private@") || strings.Contains(string(raw), "CI, tests") {
				t.Fatal("personal data retained")
			}
		} else if len(r.Days) != 0 {
			t.Fatal("fabricated usage")
		}
		if strings.Contains(tc.status, "balanceMicroCents") {
			if len(r.Balances) != 1 || r.Balances[0].TotalMicros != 42500000 || r.Balances[0].Currency != "USD" {
				t.Fatal(r)
			}
		} else if len(r.Balances) > 0 {
			t.Fatal("fabricated balance")
		}
	}
}

func TestOpenCodeInvalidExport(t *testing.T) {
	c := client{key: token}
	for _, s := range []string{"", "day,model\r\n", exportRows + "partial", strings.Replace(exportRows, "example,5", "example,-1", 1), strings.Replace(exportRows, "2026-02-28", "2026-03-01", 1)} {
		if days, err := c.openCodeDays([]byte(s), now); err != domain.ErrAccountResponse || len(days) != 0 {
			t.Fatal("accepted invalid CSV", err)
		}
	}
}
