package billing

import (
	"testing"

	"shihen/internal/domain"
)

func TestMiniMaxPlan(t *testing.T) {
	r, err := quotaFixture(t, domain.ProviderMiniMaxCN, token, "https://api.minimaxi.com/v1/token_plan/remains", `{
 "base_resp":{"status_code":0},"current_subscribe_title":"Max",
 "model_remains":[{"model_name":"MiniMax-M3","start_time":1772305200000,"end_time":1772323200000,
 "current_interval_total_count":200,"current_interval_usage_count":"50","current_interval_remaining_percent":"75",
 "current_weekly_total_count":1000,"current_weekly_usage_count":300,"weekly_end_time":1772605200000},
 {"model_name":"test","current_interval_total_count":80,"current_interval_usage_count":5,"current_interval_remaining_percent":40}]}`)
	if err != nil || r.Plan != "Max" || len(r.Windows) != 3 {
		t.Fatal(err, r)
	}
	short, week, uncertain := r.Windows[0], r.Windows[1], r.Windows[2]
	if short.Label != "MiniMax-M3 · 5h" || *short.Remaining != 150 || *week.RemainingPct != 30 || *week.Used != 700 || week.ResetMS != 1772605200000 || *uncertain.RemainingPct != 40 || uncertain.Limit != nil {
		t.Fatal(r)
	}
	r, err = quotaFixture(t, domain.ProviderMiniMax, "sk-api-demo", "https://api.minimax.io/account/query_balance", `{"available_amount":"5.036"}`)
	if err != nil || len(r.Windows) > 0 || len(r.Balances) != 1 || r.Balances[0].Currency != "USD" || r.Balances[0].TotalMicros != 5036000 {
		t.Fatal(err, r)
	}
}
