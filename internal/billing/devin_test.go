package billing

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"shihen/internal/domain"
)

func TestDevinConsumption(t *testing.T) {
	for _, org := range []string{"", "org-123"} {
		r, err := fetch(t.Context(), domain.APIAccount{Provider: domain.ProviderDevin, ProjectID: org}, token, now, mockTransport(func(req *http.Request) (*http.Response, error) {
			scope := "enterprise"
			if org != "" {
				scope = "organizations/" + org
			}
			start := time.Date(2026, 1, 30, 8, 0, 0, 0, time.UTC)
			if req.URL.Host != "api.devin.ai" || req.Header.Get("Authorization") != "Bearer "+token || req.URL.Path != "/v3/"+scope+"/consumption/daily" || req.URL.Query().Get("time_after") != fmt.Sprint(start.Unix()) || req.URL.Query().Get("time_before") != fmt.Sprint(now.Unix()) {
				t.Fatal(req.URL)
			}
			return response(200, `{"total_acus":26.5,"consumption_by_date":[]}`)
		}))
		if err != nil || len(r.Windows) != 1 || r.Windows[0].Unit != "ACU" || *r.Windows[0].Used != 26.5 || len(r.Days) > 0 || r.Windows[0].Limit != nil {
			t.Fatal(err, r)
		}
	}
}
