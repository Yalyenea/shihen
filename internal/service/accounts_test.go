package service

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"shihen/internal/domain"
)

type accountDB struct {
	testStore
	accounts    map[string]domain.APIAccount
	reports     map[string]domain.APIReport
	writesCount int
	failSave    bool
	failRead    bool
}

func (db *accountDB) ListAccounts(context.Context) ([]domain.APIAccount, error) {
	var list []domain.APIAccount
	for _, a := range db.accounts {
		list = append(list, a)
	}
	return list, nil
}
func (db *accountDB) SaveAccount(_ context.Context, a domain.APIAccount) error {
	if db.failSave {
		return errors.New("db failed")
	}
	db.accounts[a.ID] = a
	return nil
}
func (db *accountDB) ResetAccount(ctx context.Context, a domain.APIAccount) error {
	if err := db.SaveAccount(ctx, a); err != nil {
		return err
	}
	delete(db.reports, a.ID)
	return nil
}
func (db *accountDB) DeleteAccount(_ context.Context, id string) error {
	delete(db.accounts, id)
	delete(db.reports, id)
	return nil
}
func (db *accountDB) SaveReport(_ context.Context, id string, r domain.APIReport) error {
	db.writesCount++
	db.reports[id] = r
	return nil
}
func (db *accountDB) ReadReport(_ context.Context, id string, since int64) (domain.APIReport, error) {
	if db.failRead {
		return domain.APIReport{}, errors.New("read failed")
	}
	return db.reports[id], nil
}
func (db *accountDB) Clear(context.Context, string) error { clear(db.reports); return nil }

func TestAccountSync(t *testing.T) {
	const env = "SHIHEN_TEST_ACCOUNT_SECRET"
	t.Setenv(env, "synthetic")
	t.Setenv(env+"_EMPTY", "")
	synctest.Test(t, func(t *testing.T) {
		ctx := t.Context()
		db := &accountDB{accounts: map[string]domain.APIAccount{}, reports: map[string]domain.APIReport{}}
		e := New(db, nil)
		manager := NewAccounts()
		e.AttachAccounts(manager, db)
		vault := map[string]string{}
		manager.set = func(id, key string) error { vault[id] = key; return nil }
		manager.get = func(id string) (string, error) { return vault[id], nil }
		manager.remove = func(id string) error { delete(vault, id); return nil }
		var calls atomic.Int32
		manager.fetch = func(ctx context.Context, a domain.APIAccount, key string, now time.Time) (domain.APIReport, error) {
			if calls.Add(1) == 3 {
				return domain.APIReport{}, domain.ErrAccountRateLimit
			}
			if key != "synthetic" {
				t.Error("wrong key")
			}
			return domain.APIReport{AtMS: now.UnixMilli(), Balances: []domain.APIBalance{{Currency: "USD", TotalMicros: 123}}}, nil
		}
		must := func(err error) {
			t.Helper()
			if err != nil {
				t.Fatal(err)
			}
			synctest.Wait()
		}
		must(e.Start(ctx))
		acc := domain.APIAccount{Name: "test", Provider: domain.ProviderDeepSeek, EnvVar: env, Enabled: true}
		missing := acc
		missing.EnvVar = env + "_EMPTY"
		if err := manager.Test(ctx, missing, ""); err != domain.ErrAccountEnvironment {
			t.Fatal("missing env", err)
		}
		if err := manager.Add(ctx, acc, "duplicate"); err != domain.ErrAccountInvalid {
			t.Fatal("ambiguous credential source", err)
		}
		must(manager.Add(ctx, acc, ""))
		first := latest(t, e)
		id := first.Accounts[0].ID
		if first.Accounts[0].Enabled || calls.Load() != 0 || len(vault) != 0 || db.accounts[id].EnvVar != env {
			t.Fatal("unexpected credential or sync at creation")
		}
		must(manager.Test(ctx, acc, ""))
		if db.writesCount != 0 || calls.Load() != 1 {
			t.Fatal("test saved data")
		}
		must(manager.SetEnabled(ctx, id, true))
		good := latest(t, e)
		if good.Accounts[0].Report.AtMS == 0 || first.Accounts[0].Enabled || calls.Load() != 2 {
			t.Fatal("enable", good.Accounts, calls.Load())
		}
		time.Sleep(syncInterval - time.Second)
		synctest.Wait()
		if calls.Load() != 2 {
			t.Fatal("early refresh")
		}

		time.Sleep(time.Second)
		synctest.Wait()
		stale := latest(t, e).Accounts[0]
		if stale.Error != domain.ErrAccountRateLimit || stale.Report.AtMS != good.Accounts[0].Report.AtMS || calls.Load() != 3 {
			t.Fatal("lost last good data", stale, calls.Load())
		}

		must(manager.Refresh(ctx, id))
		if calls.Load() != 4 || latest(t, e).Accounts[0].Error != nil {
			t.Fatal("retry failed")
		}
		e.SetAI(domain.AISettings{Disabled: true})
		synctest.Wait()
		if err := manager.Refresh(ctx, id); err != domain.ErrAccountPaused {
			t.Fatal(err)
		}
		if err := manager.Test(ctx, acc, ""); err != domain.ErrAccountPaused {
			t.Fatal(err)
		}
		e.SetAI(domain.AISettings{})
		synctest.Wait()
		must(manager.SetEnabled(ctx, id, false))
		if err := manager.Refresh(ctx, id); err != domain.ErrAccountPaused {
			t.Fatal(err)
		}
		acc.EnvVar = ""
		db.failSave = true
		if err := manager.Add(ctx, acc, "synthetic"); err != domain.ErrAccountStorage || len(vault) > 0 {
			t.Fatal("key rollback", err)
		}
		db.failSave = false
		must(manager.Add(ctx, acc, "synthetic"))
		second := latest(t, e).Accounts[1].ID
		must(manager.SetEnabled(ctx, second, true))
		if len(vault) != 1 || db.reports[second].AtMS == 0 {
			t.Fatal("missing keyring report")
		}
		must(manager.Delete(ctx, second))
		if len(vault) != 0 || len(db.accounts) != 1 {
			t.Fatal("delete left credential")
		}
		// A canceled HTTP callback can still return success. Neither it nor a
		// second simultaneous refresh should undo the clear.
		manager.fetch = func(ctx context.Context, _ domain.APIAccount, _ string, now time.Time) (domain.APIReport, error) {
			<-ctx.Done()
			return domain.APIReport{AtMS: now.UnixMilli()}, nil
		}
		must(manager.SetEnabled(ctx, id, true))
		if err := manager.Refresh(ctx, id); err != domain.ErrAccountBusy {
			t.Fatal(err)
		}
		must(e.Clear(ctx, "ai"))
		if len(db.reports) > 0 || latest(t, e).Accounts[0].Report.AtMS != 0 {
			t.Fatal("report returned after clear")
		}
		must(manager.Delete(ctx, id))
		if len(latest(t, e).Accounts) > 0 {
			t.Fatal("stale account")
		}
		must(e.Shutdown(ctx))
	})
}

func withAccount(t *testing.T, run func(*testing.T, *Accounts, *accountDB, map[string]string, domain.APIAccount)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		acc := domain.APIAccount{ID: "acct", Provider: domain.ProviderOpenAI, Name: "Work", Enabled: true}
		db := &accountDB{
			accounts: map[string]domain.APIAccount{acc.ID: acc},
			reports:  map[string]domain.APIReport{acc.ID: {AtMS: time.Now().UnixMilli()}},
		}
		e := New(db, nil)
		a := NewAccounts()
		e.AttachAccounts(a, db)
		vault := map[string]string{acc.ID: "old"}
		a.get = func(id string) (string, error) { return vault[id], nil }
		a.set = func(id, key string) error { vault[id] = key; return nil }
		a.remove = func(id string) error { delete(vault, id); return nil }
		a.fetch = func(_ context.Context, _ domain.APIAccount, _ string, now time.Time) (domain.APIReport, error) {
			return domain.APIReport{AtMS: now.UnixMilli()}, nil
		}
		if err := e.Start(t.Context()); err != nil {
			t.Fatal(err)
		}
		defer func() {
			if err := e.Shutdown(t.Context()); err != nil {
				t.Error(err)
			}
		}()
		synctest.Wait()
		run(t, a, db, vault, acc)
	})
}

func TestAccountMetadataRejectsKeys(t *testing.T) {
	withAccount(t, func(t *testing.T, a *Accounts, db *accountDB, vault map[string]string, old domain.APIAccount) {
		const fake = "abcdefghijklmnopqrstuvwx123456"
		for _, prefix := range []string{"ghp_", "github_pat_", "user_", "sk-proj-"} {
			for _, field := range []string{"name", "variable", "project"} {
				acc := old
				switch field {
				case "name":
					acc.Name = "Work " + prefix + fake
				case "variable":
					acc.EnvVar = prefix + fake
				case "project":
					acc.ProjectID = prefix + fake
				}
				if err := a.Update(t.Context(), acc, ""); err != domain.ErrAccountInvalid {
					t.Fatal(prefix, field, err)
				}
				if err := a.Test(t.Context(), acc, ""); err != domain.ErrAccountInvalid {
					t.Fatal(prefix, field, err)
				}
				if acc.EnvVar == "" {
					acc.EnvVar = "MOCK_KEY"
				}
				if err := a.Add(t.Context(), acc, ""); err != domain.ErrAccountInvalid {
					t.Fatal(prefix, field, err)
				}
			}
		}
		if len(db.accounts) != 1 || db.accounts[old.ID] != old || vault[old.ID] != "old" {
			t.Fatal("invalid metadata changed stored state")
		}
	})
}

func TestAccountUpdate(t *testing.T) {
	withAccount(t, func(t *testing.T, a *Accounts, db *accountDB, vault map[string]string, old domain.APIAccount) {
		ctx := t.Context()
		next := old
		next.Name = " Personal "
		next.Enabled = false
		if err := a.Update(ctx, next, ""); err != nil {
			t.Fatal(err)
		}
		view := latest(t, a.engine).Accounts[0]
		if !view.Enabled || view.Name != "Personal" || view.Report.AtMS == 0 || vault[old.ID] != "old" {
			t.Fatal("rename changed billing identity")
		}
		if err := a.Update(ctx, next, "new"); err != nil {
			t.Fatal(err)
		}
		updated := latest(t, a.engine).Accounts[0]
		if updated.Enabled || updated.Report.AtMS != 0 || len(db.reports) != 0 || vault[old.ID] != "new" || view.Report.AtMS == 0 {
			t.Fatal("replacement left stale reports")
		}
		next.EnvVar = "SHIHEN_FIXTURE_KEY"
		if err := a.Update(ctx, next, ""); err != nil || len(vault) != 0 || db.accounts[old.ID].EnvVar != next.EnvVar {
			t.Fatal("switch to env", err)
		}
		next.EnvVar = ""
		if err := a.Update(ctx, next, ""); err != domain.ErrAccountInvalid {
			t.Fatal("missing replacement", err)
		}
		if err := a.Update(ctx, next, "last"); err != nil || vault[old.ID] != "last" || db.accounts[old.ID].EnvVar != "" {
			t.Fatal("switch to keyring", err)
		}
	})
}

func TestAccountRollbackReservation(t *testing.T) {
	for _, failRollback := range []bool{false, true} {
		withAccount(t, func(t *testing.T, a *Accounts, db *accountDB, vault map[string]string, old domain.APIAccount) {
			ctx := t.Context()
			db.failSave = true
			entered, release := make(chan struct{}), make(chan struct{})
			a.set = func(id, key string) error {
				if key == "old" {
					close(entered)
					<-release
					if failRollback {
						return errors.New("locked")
					}
				}
				vault[id] = key
				return nil
			}
			done := make(chan error, 1)
			go func() { done <- a.Update(ctx, old, "replacement") }()
			<-entered
			if !latest(t, a.engine).Accounts[0].Busy {
				t.Error("released reservation during rollback")
			}
			if err := a.Refresh(ctx, old.ID); err != domain.ErrAccountBusy {
				t.Error("refresh leaked into rollback", err)
			}
			if err := a.Test(ctx, old, ""); err != domain.ErrAccountBusy {
				t.Error("probe leaked into rollback", err)
			}
			if err := a.Update(ctx, old, "next"); err != domain.ErrAccountBusy {
				t.Error("edit overtook rollback", err)
			}
			if err := a.Delete(ctx, old.ID); err != domain.ErrAccountBusy {
				t.Error("delete overtook rollback", err)
			}
			time.Sleep(syncInterval + time.Second)
			synctest.Wait()
			if db.writesCount != 0 {
				t.Error("scheduled refresh used pending key")
			}
			db.failSave = false
			close(release)
			err := <-done
			v := latest(t, a.engine).Accounts[0]
			if v.Busy || v.Error != err {
				t.Fatal(v.Error, err)
			}
			if failRollback {
				if err != domain.ErrAccountSecret || v.Enabled || db.accounts[old.ID].Enabled {
					t.Fatal("uncertain credential not paused", err)
				}
			} else if err != domain.ErrAccountStorage || v.APIAccount != old || vault[old.ID] != "old" {
				t.Fatal("failed to restore previous state", err)
			}
		})
	}
}

func TestStoredAccountProbe(t *testing.T) {
	withAccount(t, func(t *testing.T, a *Accounts, db *accountDB, vault map[string]string, old domain.APIAccount) {
		ctx := t.Context()
		other := old
		other.Provider = domain.ProviderDeepSeek
		if err := a.Test(ctx, other, ""); err != domain.ErrAccountInvalid {
			t.Fatal("redirected credential", err)
		}
		var calls atomic.Int32
		a.fetch = func(_ context.Context, _ domain.APIAccount, key string, _ time.Time) (domain.APIReport, error) {
			if key != "preview" {
				t.Error("wrong probe credential")
			}
			calls.Add(1)
			return domain.APIReport{}, nil
		}
		if err := a.Test(ctx, old, "preview"); err != nil || vault[old.ID] != "old" || db.writesCount != 0 || calls.Load() != 1 {
			t.Fatal("probe changed stored identity", err)
		}
		entered, release := make(chan struct{}), make(chan struct{})
		var reads atomic.Int32
		a.get = func(id string) (string, error) {
			if reads.Add(1) == 1 {
				close(entered)
				<-release
			}
			return vault[id], nil
		}
		done := make(chan error, 1)
		go func() { done <- a.Test(ctx, old, "") }()
		<-entered
		if err := a.Test(ctx, old, ""); err != domain.ErrAccountBusy {
			t.Error("overlapping probe", err)
		}
		if err := a.Update(ctx, old, "replacement"); err != nil {
			t.Error(err)
		}
		close(release)
		if err := <-done; err != domain.ErrAccountPaused || calls.Load() != 1 {
			t.Fatal("superseded probe sent new key", err)
		}
		if v := latest(t, a.engine).Accounts[0]; v.Busy || v.Error != nil || v.Enabled {
			t.Fatal("stale probe changed updated account")
		}
	})
}

func TestEnvironmentIdentity(t *testing.T) {
	const env = "SHIHEN_BILLING_FIXTURE_KEY"
	t.Setenv(env, "test-key-a")
	t.Setenv(env+"_NEW", "test-key-b")
	synctest.Test(t, func(t *testing.T) {
		ctx := t.Context()
		acc := domain.APIAccount{ID: "fixture", Name: "Fixture", Provider: domain.ProviderOpenRouter, EnvVar: env, Enabled: true}
		db := &accountDB{
			accounts: map[string]domain.APIAccount{acc.ID: acc},
			reports:  map[string]domain.APIReport{acc.ID: {AtMS: time.Now().UnixMilli()}}, // pre-tag report
		}
		var calls atomic.Int32
		start := func() *Accounts {
			e := New(db, nil)
			a := NewAccounts()
			e.AttachAccounts(a, db)
			a.fetch = func(_ context.Context, _ domain.APIAccount, key string, now time.Time) (domain.APIReport, error) {
				calls.Add(1)
				if key != "test-key-a" && key != "test-key-b" {
					t.Error("unexpected key")
				}
				return domain.APIReport{AtMS: now.UnixMilli()}, nil
			}
			if err := e.Start(ctx); err != nil {
				t.Fatal(err)
			}
			synctest.Wait()
			return a
		}
		a := start()
		if err := a.Refresh(ctx, acc.ID); err != nil {
			t.Fatal(err)
		}
		first := db.reports[acc.ID]
		if first.EnvTag == "" || first.EnvTag != environmentTag(acc.ID, "test-key-a") || first.EnvTag == environmentTag("other", "test-key-a") {
			t.Fatal("credential tag missing or shared between accounts")
		}
		if err := a.engine.Shutdown(ctx); err != nil {
			t.Fatal(err)
		}
		t.Setenv(env, "test-key-b")
		db.failRead = true
		a = start()
		defer func() {
			if err := a.engine.Shutdown(ctx); err != nil {
				t.Error(err)
			}
		}()
		if err := a.Refresh(ctx, acc.ID); err != domain.ErrAccountStorage {
			t.Fatal("unavailable tag", err)
		}
		db.failRead = false
		if err := a.Refresh(ctx, acc.ID); err != domain.ErrAccountChanged {
			t.Fatal("rotated key", err)
		}
		if err := a.Test(ctx, acc, ""); err != domain.ErrAccountChanged {
			t.Fatal("probe", err)
		}
		time.Sleep(syncInterval + time.Second)
		v := latest(t, a.engine).Accounts[0]
		if v.Error != domain.ErrAccountChanged || db.reports[acc.ID].EnvTag != first.EnvTag || db.writesCount != 1 || calls.Load() != 1 {
			t.Fatal("rotated key reached provider or replaced history")
		}
		t.Setenv(env, "")
		if err := a.Refresh(ctx, acc.ID); err != domain.ErrAccountEnvironment {
			t.Fatal("missing env", err)
		}
		if err := a.SetEnabled(ctx, acc.ID, false); err != nil {
			t.Fatal(err)
		}
		time.Sleep(syncInterval + time.Second)
		if v := latest(t, a.engine).Accounts[0]; v.Error != nil || v.Busy || v.Enabled || calls.Load() != 1 {
			t.Fatal("disabled account was queried")
		}
		acc.EnvVar = env + "_NEW"
		if err := a.Test(ctx, acc, ""); err != nil {
			t.Fatal("explicit probe of replacement variable", err)
		}
		if err := a.Update(ctx, acc, ""); err != nil || len(db.reports) != 0 {
			t.Fatal("reset on explicit credential change", err)
		}
		if err := a.SetEnabled(ctx, acc.ID, true); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if db.reports[acc.ID].EnvTag != environmentTag(acc.ID, "test-key-b") || db.writesCount != 2 || calls.Load() != 3 {
			t.Fatal("replacement identity not saved")
		}
	})
}

func TestAccountLocalAgentIDs(t *testing.T) {
	for _, agents := range []string{"", "codex", "qoder-cn pi agy", strings.Repeat("a", 512)} {
		if !validAccount(domain.APIAccount{Provider: domain.ProviderOpenAI, LocalAgents: agents}) {
			t.Fatal(agents)
		}
	}
	for _, agents := range []string{" codex", "codex ", "pi  agy", "pi\nagy", "PI", "foo.bar", "pi sk-abcdefghijklmnopqrstuv", strings.Repeat("a", 513)} {
		if validAccount(domain.APIAccount{Provider: domain.ProviderOpenAI, LocalAgents: agents}) {
			t.Fatal(agents)
		}
	}
}
