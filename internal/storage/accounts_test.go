package storage

import (
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/plugins/sqlite"
	"shihen/internal/domain"
)

func TestAccountMigrationAndReset(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "subscription.db")
	old, err := sqlite.Open(ctx, path, sqlite.OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for i, schema := range []string{schemaV1, schemaV2, schemaV3, schemaV4, schemaV5, schemaV6, schemaV7, schemaV8, schemaV9} {
		if err := execMigration(ctx, old, schema, i+1); err != nil {
			t.Fatal(err)
		}
	}
	for _, q := range []string{
		"INSERT INTO api_accounts VALUES('a','openai','work','proj','KEY',1)",
		"INSERT INTO api_accounts VALUES('b','deepseek','home','','',0)",
		"INSERT INTO api_samples(account_id,at_ms,balances,daily_micros) VALUES('a',10,'null',25),('b',20,'null',50)",
		"INSERT INTO api_days(account_id,start_ms,currency,cost_micros,models) VALUES('a',1,'USD',25,'null')",
	} {
		if _, err := old.Execute(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}
	db := openTest(t, path)
	a := domain.APIAccount{ID: "a", Provider: "openai", Name: "work", ProjectID: "proj", EnvVar: "KEY", Enabled: true}
	b := domain.APIAccount{ID: "b", Provider: "deepseek", Name: "home"}
	check := func(want domain.APIAccount, report domain.APIReport) {
		t.Helper()
		if accounts, err := db.ListAccounts(ctx); err != nil || !slices.Equal(accounts, []domain.APIAccount{want, b}) {
			t.Fatal(accounts, err)
		}
		if got, err := db.ReadReport(ctx, a.ID, 0); err != nil || !reflect.DeepEqual(got, report) {
			t.Fatal(got, err)
		}
		if got, err := db.ReadReport(ctx, b.ID, 0); err != nil || got.AtMS != 20 {
			t.Fatal(got, err)
		}
	}
	legacy := domain.APIReport{AtMS: 10, DailyMicros: new(int64(25)), Days: []domain.APIDay{{StartMS: 1, Currency: "USD", CostMicros: new(int64(25))}}}
	check(a, legacy)
	a.Name = "updated"
	a.LocalAgents = "pi omp"
	if err := db.SaveAccount(ctx, a); err != nil {
		t.Fatal(err)
	}
	check(a, legacy)
	changed := domain.APIAccount{ID: "a", Provider: "compatible", Name: "plan", Endpoint: "https://example.org/api", EnvVar: "PLAN_KEY"}
	// Fail the final statement after the transaction removes both history tables' rows.
	if _, err := db.db.Execute(ctx, `CREATE TEMP TRIGGER reject_reset BEFORE UPDATE ON api_accounts
 BEGIN SELECT RAISE(ABORT,'test rollback'); END`); err != nil {
		t.Fatal(err)
	}
	if err := db.ResetAccount(ctx, changed); err == nil {
		t.Fatal("expected rollback")
	}
	check(a, legacy)
	if _, err := db.db.Execute(ctx, "DROP TRIGGER reject_reset"); err != nil {
		t.Fatal(err)
	}
	if err := db.ResetAccount(ctx, changed); err != nil {
		t.Fatal(err)
	}
	check(changed, domain.APIReport{})
	fresh := domain.APIReport{AtMS: 30, EnvTag: "fixture", Plan: "Pro", Windows: []domain.APIWindow{
		{Label: "daily", Unit: "requests", Limit: new(25.0), Used: new(25.0), Remaining: new(0.0), ResetMS: 40},
		{Label: "weekly", RemainingPct: new(70.5), ResetMS: 50},
	}}
	if err := db.SaveReport(ctx, changed.ID, fresh); err != nil {
		t.Fatal(err)
	}
	check(changed, fresh)
}

func TestAccountReports(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "accounts.db")
	db := openTest(t, path)
	a := domain.APIAccount{ID: "a", Name: "work", Provider: domain.ProviderOpenAI, ProjectID: "proj", EnvVar: "WORK_ADMIN_KEY", Enabled: true}
	b := domain.APIAccount{ID: "b", Name: "personal", Provider: domain.ProviderDeepSeek}
	for _, account := range []domain.APIAccount{a, b} {
		if err := db.SaveAccount(ctx, account); err != nil {
			t.Fatal(err)
		}
	}
	check := func(id string, since int64, want domain.APIReport) {
		t.Helper()
		got, err := db.ReadReport(ctx, id, since)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("report %q: %+v; want %+v (%v)", id, got, want, err)
		}
	}
	check(a.ID, 0, domain.APIReport{})
	const day int64 = 86400000
	first := domain.APIDay{StartMS: day, Currency: "USD", CostMicros: new(int64(500)), Models: []domain.APIModelUsage{{Model: "demo", InputTokens: 25, CachedTokens: 2, OutputTokens: 10, Requests: 4}}}
	r := domain.APIReport{AtMS: day*2 + 1, Days: []domain.APIDay{first, {StartMS: day * 2, Currency: "USD", CostMicros: new(int64(5))}}}
	for range 2 {
		if err := db.SaveReport(ctx, a.ID, r); err != nil {
			t.Fatal(err)
		}
	}
	if count, err := db.CountBefore(ctx, r.AtMS+1); err != nil || count != 3 {
		t.Fatal("duplicate samples", count, err)
	}
	last := domain.APIReport{AtMS: r.AtMS + 1, Days: []domain.APIDay{{StartMS: day * 2, Currency: "USD", CostMicros: new(int64(0))}}}
	if err := db.SaveReport(ctx, a.ID, last); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveReport(ctx, a.ID, r); err != nil {
		t.Fatal(err)
	}
	check(a.ID, day*2, last)
	last.Days = append([]domain.APIDay{first}, last.Days...)
	balance := domain.APIReport{AtMS: day * 3, Balances: []domain.APIBalance{
		{Currency: "CNY", TotalMicros: 123, GrantedMicros: new(int64(0)), ToppedUpMicros: new(int64(123))},
		{Currency: "USD", TotalMicros: 5},
	}, KeyLimitMicros: new(int64(78)), KeyRemainingMicros: new(int64(0)), DailyMicros: new(int64(1)), WeeklyMicros: new(int64(2)), MonthlyMicros: new(int64(3))}
	if err := db.SaveReport(ctx, b.ID, balance); err != nil {
		t.Fatal(err)
	}
	a.Enabled = false
	if err := db.SaveAccount(ctx, a); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db = openTest(t, path)
	if list, err := db.ListAccounts(ctx); err != nil || !slices.Equal(list, []domain.APIAccount{a, b}) {
		t.Fatal(list, err)
	}
	check(a.ID, 0, last)
	check(b.ID, day*4, balance)
	h, err := db.Read(ctx, domain.Window{Location: time.UTC, FromMS: day, ToMS: day * 4})
	if err != nil || len(h.AI) > 0 || len(h.Quotas) > 0 || h.Days[0].AI.Events != 0 {
		t.Fatal("cloud records counted as local tokens", err)
	}
	if err := db.DeleteAccount(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveReport(ctx, a.ID, last); err == nil {
		t.Fatal("account reappeared after late refresh")
	}
	check(a.ID, 0, domain.APIReport{})
	check(b.ID, 0, balance)
	if n, err := db.CountBefore(ctx, day*4); err != nil || n != 1 {
		t.Fatal("orphaned rows", n, err)
	}
}

func TestAccountReportCoverage(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "coverage.db")
	db := openTest(t, path)
	const day int64 = 86400000
	store := func(id string, r domain.APIReport) {
		t.Helper()
		if err := db.SaveReport(ctx, id, r); err != nil {
			t.Fatal(err)
		}
	}
	usage := domain.APIDay{
		StartMS: day, Currency: "USD", CostMicros: new(int64(60)),
		Models: []domain.APIModelUsage{{Model: "demo", InputTokens: 500}},
	}
	balance := domain.APIReport{AtMS: day + 2, Balances: []domain.APIBalance{{Currency: "USD", TotalMicros: 100}}}
	for _, provider := range []string{domain.ProviderOpenCodeZen, domain.ProviderDeepSeek, domain.ProviderOpenRouter} {
		if err := db.SaveAccount(ctx, domain.APIAccount{ID: provider, Provider: provider}); err != nil {
			t.Fatal(err)
		}
		if provider == domain.ProviderOpenRouter {
			for i := int64(1); i <= 2; i++ {
				cost := new(i * 10)
				store(provider, domain.APIReport{AtMS: i*day + 1, DailyMicros: cost,
					Days: []domain.APIDay{{StartMS: i * day, Currency: "USD", CostMicros: cost}}})
			}
			continue
		}
		store(provider, domain.APIReport{AtMS: day + 1, Days: []domain.APIDay{usage}})
		store(provider, balance)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db = openTest(t, path)
	for _, id := range []string{domain.ProviderOpenCodeZen, domain.ProviderDeepSeek} {
		if got, err := db.ReadReport(ctx, id, 0); err != nil || !reflect.DeepEqual(got, balance) {
			t.Fatalf("balance-only refresh included stale usage for %s: %+v %v", id, got, err)
		}
	}
	got, err := db.ReadReport(ctx, domain.ProviderOpenRouter, 0)
	if err != nil || len(got.Days) != 2 || *got.Days[0].CostMicros != 10 || *got.Days[1].CostMicros != 20 {
		t.Fatal("daily trend lost", got, err)
	}
	// A temporary lack of usage access must not delete previously captured history.
	store(domain.ProviderOpenCodeZen, domain.APIReport{AtMS: 2*day + 1, Days: []domain.APIDay{{StartMS: 2 * day}}})
	got, err = db.ReadReport(ctx, domain.ProviderOpenCodeZen, 0)
	if err != nil || len(got.Days) != 2 || !reflect.DeepEqual(got.Days[0], usage) || len(got.Balances) != 0 {
		t.Fatal("usage access restored", got, err)
	}
}

func TestAccountRetention(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "prune.db")
	db := openTest(t, path)
	a := domain.APIAccount{ID: "demo", Provider: domain.ProviderOpenAI, Name: "API"}
	if err := db.SaveAccount(ctx, a); err != nil {
		t.Fatal(err)
	}
	today := time.Now().UTC().Truncate(24 * time.Hour)
	yesterday := today.AddDate(0, 0, -1).UnixMilli()
	report := domain.APIReport{AtMS: yesterday, Days: []domain.APIDay{{StartMS: yesterday}}}
	if err := db.SaveReport(ctx, a.ID, report); err != nil {
		t.Fatal(err)
	}
	if err := db.Prune(ctx, today.UnixMilli()); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db = openTest(t, path)
	report.AtMS = today.UnixMilli()
	report.Days = append(report.Days, domain.APIDay{StartMS: report.AtMS})
	if err := db.SaveReport(ctx, a.ID, report); err != nil {
		t.Fatal(err)
	}
	if got, err := db.ReadReport(ctx, a.ID, 0); err != nil || len(got.Days) != 1 || got.Days[0].StartMS != report.AtMS {
		t.Fatal("pruned day restored", got, err)
	}
	for _, scope := range []string{"ai", "all"} {
		if err := db.Clear(ctx, scope); err != nil {
			t.Fatal(err)
		}
		if list, err := db.ListAccounts(ctx); err != nil || !slices.Equal(list, []domain.APIAccount{a}) {
			t.Fatal("lost account metadata", list, err)
		}
		if err := db.SaveReport(ctx, a.ID, report); err != nil {
			t.Fatal(err)
		}
		if got, err := db.ReadReport(ctx, a.ID, 0); err != nil || got.AtMS != 0 || len(got.Days) != 0 {
			t.Fatal("stale result restored", got, err)
		}
		next := time.Now().UnixMilli() + 1
		fresh := domain.APIReport{AtMS: next, Days: report.Days}
		if err := db.SaveReport(ctx, a.ID, fresh); err != nil {
			t.Fatal(err)
		}
		if got, err := db.ReadReport(ctx, a.ID, 0); err != nil || got.AtMS != next || len(got.Days) != 0 {
			t.Fatal("reimported billing history", got, err)
		}
	}
}
