package billing

import (
	"net/http"
	"testing"
	"time"

	"shihen/internal/domain"
)

func TestCopilotBillingScopes(t *testing.T) {
	for _, org := range []string{"", "org-name"} {
		calls := 0
		r, err := fetch(t.Context(), domain.APIAccount{Provider: domain.ProviderCopilot, ProjectID: org}, token, now, mockTransport(func(req *http.Request) (*http.Response, error) {
			calls++
			if req.Method != "GET" || req.URL.Host != "api.github.com" || req.Header.Get("Authorization") != "Bearer "+token || req.Header.Get("X-GitHub-Api-Version") != "2026-03-10" {
				t.Fatal("invalid request")
			}
			path := "/organizations/" + org
			if org == "" {
				if calls == 1 && req.URL.Path == "/user" {
					return response(200, `{"login":"user-test"}`)
				}
				path = "/users/user-test"
			}
			if req.URL.Path != path+"/settings/billing/ai_credit/usage" || req.URL.Query().Get("year") != "2026" || req.URL.Query().Get("month") != "2" {
				t.Fatal(req.URL)
			}
			return response(200, `{"usageItems":[{"product":"Copilot AI Credits","unitType":"ai-credits","grossQuantity":44,"netAmount":0},{"product":"Copilot","unitType":"credits","grossQuantity":0.75,"netAmount":0.0075},{"product":"Models","unitType":"credits","grossQuantity":20,"netAmount":0.2}]}`)
		}))
		if err != nil || len(r.Windows) != 2 || *r.Windows[0].Used != 44.75 || *r.Windows[1].Used != 0.0075 || r.Windows[0].Limit != nil || r.Windows[0].ResetMS != time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC).UnixMilli() {
			t.Fatal(r, err)
		}
	}
}

func TestCopilotInvalid(t *testing.T) {
	_, err := fetch(t.Context(), domain.APIAccount{Provider: domain.ProviderCopilot, ProjectID: "../user"}, token, now, mockTransport(func(req *http.Request) (*http.Response, error) {
		t.Fatal("invalid organization reached the network")
		return nil, nil
	}))
	if err != domain.ErrAccountInvalid {
		t.Fatal(err)
	}
}
