package billing

import (
	"net/http"
	"testing"

	"shihen/internal/domain"
)

func TestMoonshotRegions(t *testing.T) {
	for _, tc := range []struct{ provider, host, currency string }{
		{domain.ProviderMoonshot, "api.moonshot.cn", "CNY"},
		{domain.ProviderMoonshotIntl, "api.moonshot.ai", "USD"},
	} {
		r, err := fetch(t.Context(), domain.APIAccount{Provider: tc.provider}, token, now, mockTransport(func(req *http.Request) (*http.Response, error) {
			if req.Method != "GET" || req.URL.String() != "https://"+tc.host+"/v1/users/me/balance" || req.Header.Get("Authorization") != "Bearer "+token {
				t.Fatal("incorrect Moonshot endpoint or auth")
			}
			return response(200, `{"code":0,"status":true,"data":{"available_balance":5.72,"cash_balance":-1.27,"voucher_balance":5.72}}`)
		}))
		if err != nil || len(r.Balances) != 1 {
			t.Fatal(tc.provider, err, r)
		}
		b := r.Balances[0]
		if b.Currency != tc.currency || b.TotalMicros != 5720000 || *b.ToppedUpMicros != -1270000 || *b.GrantedMicros != 5720000 {
			t.Fatal("invalid conversion", b)
		}
	}
}

func TestMoonshotInvalidResponse(t *testing.T) {
	for _, body := range []string{
		`{"code":401,"status":false,"data":{"available_balance":20,"voucher_balance":10,"cash_balance":10}}`,
		`{"code":0,"status":true,"data":{"available_balance":null,"cash_balance":0,"voucher_balance":0}}`,
		`{"code":0,"status":true,"data":{"available_balance":0,"cash_balance":5,"voucher_balance":-5}}`,
	} {
		_, err := fetch(t.Context(), domain.APIAccount{Provider: domain.ProviderMoonshot}, token, now, mockTransport(func(*http.Request) (*http.Response, error) { return response(200, body) }))
		if err != domain.ErrAccountResponse {
			t.Fatal(err)
		}
	}
}
