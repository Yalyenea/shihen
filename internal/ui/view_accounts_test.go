package ui

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"shihen/internal/domain"
)

func TestBillDaySeries(t *testing.T) {
	now := time.Date(2026, 12, 24, 4, 0, 0, 0, time.FixedZone("east", 8*3600))
	day := func(offset int) int64 { return time.Date(2026, 12, 23+offset, 0, 0, 0, 0, time.UTC).UnixMilli() }
	model := domain.APIModelUsage{Model: "test", InputTokens: 11, CachedTokens: 4, OutputTokens: 2, Requests: 3}
	series, rows := billData(domain.APIReport{AtMS: now.UnixMilli(), Days: []domain.APIDay{
		{StartMS: day(-30), Currency: "usd", CostMicros: new(int64(200)), Models: []domain.APIModelUsage{model}},
		{StartMS: day(-29), Currency: "usd", CostMicros: new(int64(0))},
		{StartMS: day(-6), Currency: "USD", CostMicros: new(int64(-20)), Models: []domain.APIModelUsage{model}},
		{StartMS: day(-5), Currency: "CNY", CostMicros: new(int64(100))},
		{StartMS: day(-3), Currency: "USD", Models: []domain.APIModelUsage{model}},
		{StartMS: day(0), Currency: "USD", CostMicros: new(int64(51))},
	}})
	usd := series["USD"]
	if usd == nil || len(usd.bars) != 30 || usd.count != 3 || usd.total != 31 || !usd.bars[0].HasData || usd.bars[26].HasData || usd.bars[29].Label != "12/23" || series["CNY"].total != 100 {
		t.Fatal(series)
	}
	if len(rows) != 1 || rows[0].InputTokens != 22 || rows[0].CachedTokens != 8 || rows[0].Requests != 6 {
		t.Fatal(rows)
	}
	if billMoney(nil, "USD") != "—" || billMoney(new(int64(0)), "USD") != "$0.00" || billMoney(&usd.total, "USD") != "0.000031 USD" {
		t.Fatal("small charges must differ from zero and absent readings")
	}
}

func TestAccountsPage(t *testing.T) {
	now := time.Now()
	d := newFakeDashboard()
	d.initial = sampleSnapshot(now.UnixMilli())
	d.initial.History.Quotas = nil
	var days []domain.APIDay
	for i := range 30 {
		days = append(days, domain.APIDay{StartMS: now.UTC().Truncate(24*time.Hour).AddDate(0, 0, i-29).UnixMilli(), Currency: "USD", CostMicros: new(int64(i%7-1) * 500000), Models: []domain.APIModelUsage{{Model: "demo-model", InputTokens: 20, OutputTokens: 5, CachedTokens: 10, Requests: 1}}})
	}
	d.initial.Accounts = []domain.AccountView{
		{APIAccount: domain.APIAccount{Provider: domain.ProviderDeepSeek, Name: "Personal", Enabled: true}, Report: domain.APIReport{AtMS: now.UnixMilli(), Balances: []domain.APIBalance{{Currency: "CNY", TotalMicros: 106745000, GrantedMicros: new(int64(17000000)), ToppedUpMicros: new(int64(89745000))}}}},
		{APIAccount: domain.APIAccount{Provider: domain.ProviderOpenRouter, Name: "Team", Enabled: true}, Report: domain.APIReport{AtMS: now.UnixMilli(), DailyMicros: new(int64(0)), MonthlyMicros: new(int64(8000000)), KeyLimitMicros: new(int64(100000000)), KeyRemainingMicros: new(int64(92000000))}},
		{APIAccount: domain.APIAccount{Provider: domain.ProviderOpenAI, Name: "Production", Enabled: true, ProjectID: "my-project"}, Report: domain.APIReport{AtMS: now.UnixMilli(), Days: days}},
		{APIAccount: domain.APIAccount{Provider: domain.ProviderOpenAI, Name: "Offline"}},
	}
	tt := ui.NewTester(Root(d), 960, 1024)
	defer tt.Close()
	tt.SetLocale("zh-Hans")
	waitForText(t, tt, "Terminal")
	for _, label := range []string{"AI", "账户"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	for _, label := range []string{"API 账户", "剩余额度", "¥17.00", "$0.00", "$92.00", "项目 my-project", "demo-model", "已暂停", "消费趋势"} {
		if !tt.HasText(label) {
			t.Fatal(label, tt.Texts())
		}
	}
	tt.SetLocale("en")
	tt.SetDark(true)
	tt.Resize(560, 1100)
	waitForText(t, tt, "Account balance")

	if len(tt.Untracked()) > 0 {
		t.Fatal(tt.Untracked())
	}
}

func TestAccountsEmptyState(t *testing.T) {
	d := newFakeDashboard()
	d.initial = sampleSnapshot(time.Now().UnixMilli())
	tt := ui.NewTester(RootWithHost(d, HostActions{Accounts: make(settingsManager, 1)}), 960, 700)
	defer tt.Close()
	tt.SetLocale("zh-Hans")
	waitForText(t, tt, "Terminal")
	for _, label := range []string{"AI", "账户"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	if !tt.HasText("在设置中添加 API 账户") {
		t.Fatal(tt.Texts())
	}
	if err := tt.Click("管理账户"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("添加账户") {
		t.Fatal(tt.Texts())
	}
}

func TestAccountPlanWindows(t *testing.T) {
	now := time.Now()
	d := newFakeDashboard()
	d.initial = sampleSnapshot(now.UnixMilli())
	d.initial.History.LiveQuotas = nil
	reset := now.Add(3 * time.Hour).UnixMilli()
	d.initial.Accounts = []domain.AccountView{
		{APIAccount: domain.APIAccount{Provider: domain.ProviderOpenCodeGo, Name: "Work", Enabled: true}, Report: domain.APIReport{AtMS: now.UnixMilli(), Plan: "Pro", Windows: []domain.APIWindow{
			{Label: "5h", Unit: "percent", RemainingPct: new(82.0), ResetMS: reset},
			{Label: "weekly", Unit: "percent", RemainingPct: new(33.0), ResetMS: reset},
			{Label: "monthly", Unit: "percent", RemainingPct: new(12.0), ResetMS: reset},
		}}},
		{APIAccount: domain.APIAccount{Provider: domain.ProviderCommandCode, Name: "Studio", Enabled: true}, Report: domain.APIReport{AtMS: now.UnixMilli(), Plan: "Plus", Windows: []domain.APIWindow{
			{Label: "5h", Unit: "credits", Limit: new(120.0), Used: new(52.5), ResetMS: reset},
			{Label: "weekly", Unit: "requests", Remaining: new(0.0), Limit: new(200.0), ResetMS: reset},
			{Label: "monthly", Unit: "tokens", Limit: new(3000000.0), Remaining: new(1040000.0), ResetMS: reset},
			{Label: "purchased", Unit: "credits", Remaining: new(80.25)},
			{Label: "free", Unit: "credits", Remaining: new(10.0)},
		}}},
		{APIAccount: domain.APIAccount{Provider: domain.ProviderOpenCodeZen, Name: "Zen", Enabled: true}, Report: domain.APIReport{AtMS: now.UnixMilli(), Balances: []domain.APIBalance{{Currency: "USD", TotalMicros: 17500000}}}},
		{APIAccount: domain.APIAccount{Provider: domain.ProviderCommandCode, Name: "Personal", Enabled: true}, Report: domain.APIReport{AtMS: now.UnixMilli(), Windows: []domain.APIWindow{
			{Label: "weekly", Unit: "USD", Used: new(25.5)},
			{Label: "monthly", Unit: "CNY", Remaining: new(3.25)},
			{Label: "expired", Unit: "percent", RemainingPct: new(39.0), ResetMS: now.Add(-time.Hour).UnixMilli()},
			{Label: "unknown", Unit: "percent"},
		}}},
	}
	tt := ui.NewTester(Root(d), 960, 850)
	defer tt.Close()
	tt.SetLocale("zh-Hans")
	waitForText(t, tt, "Terminal")
	for _, name := range []string{"AI", "账户"} {
		if err := tt.Click(name); err != nil {
			t.Fatal(err)
		}
	}
	for _, want := range []string{"Pro", "82%", "每周", "每月", "67.5 / 120 积分", "0 / 200 次请求", "1.04M / 3.00M Token", "80.25 积分", "已购积分", "免费积分", "$17.50", "已用 $25.50", "剩余 ¥3.25", "等待更新", "—", "重置"} {
		if !tt.HasText(want) {
			t.Fatal(want, tt.Texts())
		}
	}
	if tt.HasText("39%") {
		t.Fatal("expired quota still shown")
	}
	tt.SetLocale("en")
	tt.SetDark(true)
	tt.Resize(560, 1050)
	waitForText(t, tt, "Purchased credits")
	if !tt.HasText("Quota remaining") || !tt.HasText("Resets") || !tt.HasText("Awaiting update") {
		t.Fatal(tt.Texts())
	}
	for _, window := range []domain.APIWindow{{}, {Used: new(5.0)}, {Limit: new(7.0)}, {Remaining: new(5.0), Limit: new(0.0)}} {
		if _, pct := planReading(window); pct != nil {
			t.Fatal("invented quota percentage", window)
		}
	}

	if len(tt.Untracked()) > 0 {
		t.Fatal(tt.Untracked())
	}
}
