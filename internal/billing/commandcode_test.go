package billing

import (
	"net/http"
	"testing"
	"time"

	"shihen/internal/domain"
)

func commandCodeFixture(t *testing.T, credits string, status int, sub string) (domain.APIReport, error) {
	t.Helper()
	c := client{key: token, http: http.Client{Transport: mockTransport(func(r *http.Request) (*http.Response, error) {
		if r.Method != "GET" || r.Header.Get("Authorization") != "Bearer "+token || r.Header.Get("Cookie") != "" {
			t.Fatal("unexpected auth or method")
		}
		switch r.URL.String() {
		case "https://api.commandcode.ai/alpha/billing/credits":
			return response(200, credits)
		case "https://api.commandcode.ai/alpha/billing/subscriptions":
			return response(status, sub)
		}
		t.Fatal("unexpected endpoint")
		return nil, nil
	})}}
	return c.commandCode(t.Context(), domain.APIAccount{Provider: domain.ProviderCommandCode}, now)
}

func TestCommandCodeQuota(t *testing.T) {
	r, err := commandCodeFixture(t, `{
 "windowLimits":{"fiveHour":{"used":"2.5","cap":10,"resetAt":1772540100},"weekly":{"used":44,"cap":"40","resetAt":"1772540100999"}},
 "credits":{"monthlyCredits":8.75,"monthlyCreditsGranted":"10","purchasedCredits":"4.125","freeCredits":0}
 }`, 200, `{"success":true,"data":{"planId":"individual-go-v1","status":"active","currentPeriodEnd":"2026-03-10T00:00:00Z"}}`)
	if err != nil || len(r.Windows) != 4 || len(r.Balances) != 0 || r.MonthlyMicros != nil || r.Plan != "individual-go-v1" {
		t.Fatal(r, err)
	}
	rolling, weekly, monthly, extra := r.Windows[0], r.Windows[1], r.Windows[2], r.Windows[3]
	if rolling.Label != "5h" || rolling.Unit != "credits" || *rolling.RemainingPct != 75 || *rolling.Remaining != 7.5 || rolling.ResetMS != 1772540100000 {
		t.Fatal(rolling)
	}
	if weekly.Label != "weekly" || *weekly.Remaining != 0 || *weekly.Used != 44 || weekly.ResetMS != 1772540100999 {
		t.Fatal(weekly)
	}
	if monthly.Label != "monthly" || *monthly.Used != 1.25 || *monthly.Limit != 10 || *monthly.RemainingPct != 87.5 || monthly.ResetMS != time.Date(2026, 3, 10, 0, 0, 0, 0, time.UTC).UnixMilli() {
		t.Fatal(monthly)
	}
	if extra.Label != "purchased" || *extra.Remaining != 4.125 || extra.Limit != nil || extra.ResetMS != 0 {
		t.Fatal(extra)
	}
}

func TestCommandCodeMissingGrant(t *testing.T) {
	const credits = `{"success":true,"data":{"credits":{"monthlyCredits":"3.5","windowLimits":{"weekly":{"cap":4,"used":0}}}}}`
	r, err := commandCodeFixture(t, credits, 503, "")
	if err != nil || r.Plan != "" || len(r.Windows) != 2 || *r.Windows[1].Remaining != 3.5 || r.Windows[1].RemainingPct != nil || r.Windows[1].ResetMS != 0 {
		t.Fatal(r, err)
	}
	for _, tc := range []struct {
		code int
		body string
		want error
	}{
		{401, "", domain.ErrAccountAuth},
		{429, "", domain.ErrAccountRateLimit},
		{200, `{"planId":"` + token + `"}`, domain.ErrAccountResponse},
	} {
		_, err = commandCodeFixture(t, credits, tc.code, tc.body)
		if err != tc.want {
			t.Fatal(tc.code, err)
		}
	}
}

func TestCommandCodeMalformed(t *testing.T) {
	for _, body := range []string{
		`{"success":false,"credits":{"monthlyCredits":42}}`,
		`{"credits":{}}`,
		`{"credits":{"monthlyCredits":"bad"}}`,
		`{"credits":{"monthlyCredits":1},"windowLimits":{"weekly":{"cap":10,"used":-1}}}`,
	} {
		if _, err := commandCodeFixture(t, body, 200, "{}"); err != domain.ErrAccountResponse {
			t.Fatal(err)
		}
	}
}
