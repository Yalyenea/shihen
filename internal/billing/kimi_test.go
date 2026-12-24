package billing

import (
	"testing"

	"shihen/internal/domain"
)

func TestKimiQuota(t *testing.T) {
	r, err := quotaFixture(t, domain.ProviderKimi, token, "https://api.kimi.com/coding/v1/usages", `{
 "user":{"membership":{"level":"Pro"}},"usages":{"limit_5h":{"used_ratio":0,"reset_time":"2026-03-01T00:00:00Z"},"limit_7d":{"used_ratio":0.625},"limit_month_total":{"used_ratio":1.1},"limit_month_code":{"used_ratio":0.4}},
 "usage":{"limit":"2048","remaining":"128"}}`)
	if err != nil || r.Plan != "Pro" || len(r.Windows) != 3 {
		t.Fatal(err, r)
	}
	if *r.Windows[0].RemainingPct != 100 || r.Windows[0].ResetMS != 1772323200000 || *r.Windows[1].RemainingPct != 37.5 || *r.Windows[2].RemainingPct != 0 {
		t.Fatal(r)
	}
	r, err = quotaFixture(t, domain.ProviderKimiIntl, token, "https://api.kimi.ai/coding/v1/usages", `{"usage":{"limit":"100","remaining":"40"},"limits":[{"window":{"duration":300,"timeUnit":"TIME_UNIT_MINUTE"},"detail":{"limit":"40","used":"2"}}]}`)
	if err != nil || len(r.Windows) != 2 || *r.Windows[0].Remaining != 38 || *r.Windows[1].Remaining != 40 {
		t.Fatal(err, r)
	}
}
