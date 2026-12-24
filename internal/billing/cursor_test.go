package billing

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"shihen/internal/domain"
)

func TestCursorCycle(t *testing.T) {
	for _, duplicate := range []bool{false, true} {
		calls := 0
		r, err := fetch(t.Context(), domain.APIAccount{Provider: domain.ProviderCursor}, token, now, mockTransport(func(req *http.Request) (*http.Response, error) {
			calls++
			username, pw, ok := req.BasicAuth()
			if !ok || username != token || pw != "" || req.Method != "POST" || req.URL.String() != "https://api.cursor.com/teams/spend" {
				t.Fatal("unexpected request")
			}
			var body struct{ Page, PageSize int }
			if json.NewDecoder(req.Body).Decode(&body) != nil || body.Page != calls || body.PageSize != 1000 {
				t.Fatal(body)
			}
			id := calls
			if duplicate {
				id = 1
			}
			return response(200, fmt.Sprintf(`{"teamMemberSpend":[{"userId":"u%d","name":"private","spendCents":12.5,"includedSpendCents":100,"overallSpendCents":112.5}],"totalPages":2,"totalMembers":2,"period":{"endDate":1790000000000}}`, id))
		}))
		if duplicate {
			if err != domain.ErrAccountResponse || len(r.Windows) > 0 {
				t.Fatal(err, r)
			}
		} else if err != nil || len(r.Windows) != 2 || *r.Windows[0].Used != 0.25 || *r.Windows[1].Used != 2 || r.Windows[0].ResetMS != 1790000000000 {
			t.Fatal(err, r)
		}
	}
}
