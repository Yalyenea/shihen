package service

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"shihen/internal/billing"
	"shihen/internal/credentials"
	"shihen/internal/domain"
)

const syncInterval = 15 * time.Minute

// Accounts is bound before Engine.Start. Only the runner updates account state.
// Secret store and HTTP operations always run outside the engine loop.
type Accounts struct {
	engine   *Engine
	db       domain.AccountStore
	fetch    func(context.Context, domain.APIAccount, string, time.Time) (domain.APIReport, error)
	get      func(string) (string, error)
	set      func(string, string) error
	remove   func(string) error
	active   context.Context
	stop     context.CancelFunc
	jobs     map[string]*accountJob
	next     map[string]time.Time
	changing map[string]bool
}

type accountJob struct {
	cancel context.CancelFunc
	done   chan error
}

func NewAccounts() *Accounts {
	return &Accounts{fetch: billing.Fetch, get: credentials.Get, set: credentials.Set, remove: credentials.Delete,
		jobs: make(map[string]*accountJob), next: make(map[string]time.Time), changing: make(map[string]bool)}
}

func (e *Engine) AttachAccounts(a *Accounts, db domain.AccountStore) {
	a.engine = e
	a.db = db
	e.cloud = a
}

var (
	projectName   = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,128}$`)
	localAgentIDs = regexp.MustCompile(`^[a-z0-9-]+( [a-z0-9-]+)*$`)
)

func validAccount(a domain.APIAccount) bool {
	if len(a.LocalAgents) > 512 || a.LocalAgents != "" && !localAgentIDs.MatchString(a.LocalAgents) {
		return false
	}
	for _, value := range []string{a.Name, a.ProjectID, a.Endpoint, a.LocalAgents} {
		if domain.LooksLikeKey(value) {
			return false
		}
	}
	if a.EnvVar != "" && !domain.ValidEnvName(a.EnvVar) {
		return false
	}
	if len(a.Name) > 128 || strings.ContainsAny(a.Name, "\r\n\t") {
		return false
	}
	if a.Provider != domain.ProviderCustom && a.Endpoint != "" {
		return false
	}
	switch a.Provider {
	case domain.ProviderOpenAI:
		return a.ProjectID == "" || projectName.MatchString(a.ProjectID)
	case domain.ProviderCustom:
		return a.ProjectID == "" && billing.ValidEndpoint(a.Endpoint)
	case domain.ProviderCopilot:
		return a.ProjectID == "" || len(a.ProjectID) <= 100 && projectName.MatchString(a.ProjectID) && !strings.ContainsAny(a.ProjectID[:1], "-_")
	case domain.ProviderDevin:
		return a.ProjectID == "" || strings.HasPrefix(a.ProjectID, "org-") && len(a.ProjectID) > 4 && projectName.MatchString(a.ProjectID)
	case domain.ProviderBailian:
		return strings.HasPrefix(a.ProjectID, "ws_") && len(a.ProjectID) > 3 && len(a.ProjectID) <= 63 && projectName.MatchString(a.ProjectID)
	case domain.ProviderOpenRouter, domain.ProviderDeepSeek, domain.ProviderOpenCodeGo, domain.ProviderOpenCodeZen,
		domain.ProviderCommandCode, domain.ProviderMoonshot, domain.ProviderMoonshotIntl, domain.ProviderAnthropic,
		domain.ProviderGLM, domain.ProviderZAI, domain.ProviderMiniMax, domain.ProviderMiniMaxCN,
		domain.ProviderKimi, domain.ProviderKimiIntl, domain.ProviderCursor:
		return a.ProjectID == ""
	}
	return false
}

// Wait for a started operation to complete before returning its result or
// rolling back an OS credential. A canceled caller must not race a commit.
func (a *Accounts) op(ctx context.Context, fn func(*runner) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	var result error
	var completed bool
	err := a.engine.runOp(context.WithoutCancel(ctx), func(r *runner) {
		if result = ctx.Err(); result == nil {
			result = fn(r)
		}
		completed = true
	})
	// runOp can observe engine shutdown and completion together. A committed
	// change still owns its keyring entry even if shutdown won that select.
	if err != nil && !completed {
		return domain.ErrAccountStorage
	}
	return result
}

func validCredentials(account domain.APIAccount, key string) bool {
	if !validAccount(account) {
		return false
	}
	if key == "" {
		return account.EnvVar != "" || account.ID != ""
	}
	return account.EnvVar == "" && !strings.ContainsAny(key, " \t\n\r") &&
		!strings.Contains(account.Endpoint, key) && !strings.Contains(account.Name, key) &&
		!strings.Contains(account.ProjectID, key) && !strings.Contains(account.LocalAgents, key)
}

func (a *Accounts) Add(ctx context.Context, account domain.APIAccount, key string) error {
	account.Name = strings.TrimSpace(account.Name)
	account.ID = ""
	account.Enabled = false
	key = strings.TrimSpace(key)
	if account.Name == "" || !validCredentials(account, key) {
		return domain.ErrAccountInvalid
	}
	account.ID = rand.Text()
	if account.EnvVar == "" {
		if a.set(account.ID, key) != nil {
			return domain.ErrAccountSecret
		}
	}
	err := a.op(ctx, func(r *runner) error {
		if a.db.SaveAccount(ctx, account) != nil {
			return domain.ErrAccountStorage
		}
		r.Accounts = append(slices.Clone(r.Accounts), domain.AccountView{APIAccount: account})
		r.publish()
		return nil
	})
	if err != nil && account.EnvVar == "" {
		if a.remove(account.ID) != nil {
			return domain.ErrAccountSecret
		}
	}
	return err
}

// Bind an environment credential to one randomly generated account ID. The
// same API key in another account must not produce a linkable identifier.
func environmentTag(id, key string) string {
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write([]byte(id))
	return hex.EncodeToString(mac.Sum(nil))
}

func (a *Accounts) previousEnvTag(ctx context.Context, v domain.AccountView) (string, error) {
	if v.EnvVar == "" || v.Report.EnvTag != "" {
		return v.Report.EnvTag, nil
	}
	// An empty cache after a failed report read is not proof of a new account.
	report, err := a.read(ctx, v.ID)
	return report.EnvTag, err
}

func (a *Accounts) query(ctx context.Context, account domain.APIAccount, key, previousTag string) (domain.APIReport, error) {
	if err := ctx.Err(); err != nil {
		return domain.APIReport{}, err
	}
	if !validAccount(account) {
		return domain.APIReport{}, domain.ErrAccountInvalid
	}
	var tag string
	if account.EnvVar != "" {
		key = strings.TrimSpace(os.Getenv(account.EnvVar))
		if key == "" {
			return domain.APIReport{}, domain.ErrAccountEnvironment
		}
		if account.ID != "" {
			tag = environmentTag(account.ID, key)
			if previousTag != "" && !hmac.Equal([]byte(tag), []byte(previousTag)) {
				return domain.APIReport{}, domain.ErrAccountChanged
			}
		}
	} else if account.ID != "" && key == "" {
		var err error
		key, err = a.get(account.ID)
		if err != nil || key == "" {
			return domain.APIReport{}, domain.ErrAccountSecret
		}
	}
	if ctx.Err() != nil {
		return domain.APIReport{}, ctx.Err()
	}
	report, err := a.fetch(ctx, account, key, time.Now())
	report.EnvTag = tag
	return report, err
}

func (a *Accounts) Test(ctx context.Context, account domain.APIAccount, key string) error {
	key = strings.TrimSpace(key)
	id := account.ID
	useStored := id != "" && key == "" && account.EnvVar == ""
	if !validCredentials(account, key) {
		return domain.ErrAccountInvalid
	}
	var test context.Context
	var cancel context.CancelFunc
	var job *accountJob
	var previousTag string
	if err := a.op(ctx, func(r *runner) error {
		if a.active == nil {
			return domain.ErrAccountPaused
		}
		i := r.accountIndex(id)
		if id != "" {
			if i < 0 || !sameService(r.Accounts[i].APIAccount, account) || useStored && r.Accounts[i].EnvVar != "" {
				return domain.ErrAccountInvalid
			}
			if r.Accounts[i].Busy {
				return domain.ErrAccountBusy
			}
			if account.EnvVar == r.Accounts[i].EnvVar {
				var err error
				previousTag, err = a.previousEnvTag(ctx, r.Accounts[i])
				if err != nil {
					return err
				}
			}
		}
		test, cancel = context.WithTimeout(a.active, 45*time.Second)
		if id != "" {
			// Changes, deletion, pause and Clear cancel a probe just like a
			// refresh, even while the system is prompting for a key.
			job = &accountJob{cancel: cancel}
			a.jobs[id] = job
			r.Accounts = slices.Clone(r.Accounts)
			r.Accounts[i].Busy = true
			r.publish()
		}
		return nil
	}); err != nil {
		return err
	}
	defer cancel()
	detach := context.AfterFunc(ctx, cancel)
	defer detach()
	_, err := a.query(test, account, key, previousTag)
	if job == nil {
		return err
	}
	return a.op(context.Background(), func(r *runner) error {
		if a.jobs[id] != job {
			return domain.ErrAccountPaused
		}
		delete(a.jobs, id)
		r.Accounts = slices.Clone(r.Accounts)
		r.Accounts[r.accountIndex(id)].Busy = false
		r.publish()
		return err
	})
}

func (r *runner) accountIndex(id string) int {
	return slices.IndexFunc(r.Accounts, func(v domain.AccountView) bool { return v.ID == id })
}

func (a *Accounts) SetEnabled(ctx context.Context, id string, enabled bool) error {
	return a.op(ctx, func(r *runner) error {
		i := r.accountIndex(id)
		if i < 0 {
			return domain.ErrAccountInvalid
		}
		if a.changing[id] {
			return domain.ErrAccountBusy
		}
		account := r.Accounts[i].APIAccount
		if account.Enabled == enabled {
			return nil
		}
		account.Enabled = enabled
		if a.db.SaveAccount(ctx, account) != nil {
			return domain.ErrAccountStorage
		}
		a.cancelJob(id)
		r.Accounts = slices.Clone(r.Accounts)
		v := &r.Accounts[i]
		v.APIAccount = account
		v.Busy = false
		v.Error = nil
		delete(a.next, id)
		if enabled && a.active != nil {
			a.start(r, i)
		}
		r.publish()
		return nil
	})
}

func sameService(old, next domain.APIAccount) bool {
	return old.Provider == next.Provider && old.Endpoint == next.Endpoint
}

func (a *Accounts) Delete(ctx context.Context, id string) error {
	return a.change(ctx, domain.APIAccount{ID: id}, "", true)
}

func (a *Accounts) Update(ctx context.Context, account domain.APIAccount, key string) error {
	account.Name = strings.TrimSpace(account.Name)
	key = strings.TrimSpace(key)
	if account.ID == "" || account.Name == "" || !validCredentials(account, key) {
		return domain.ErrAccountInvalid
	}
	return a.change(ctx, account, key, false)
}

// Reserve the account during system prompts. A credential cannot be redirected
// to a different service by editing a saved account.
func (a *Accounts) change(ctx context.Context, next domain.APIAccount, key string, remove bool) error {
	id := next.ID
	var old domain.APIAccount
	if err := a.op(ctx, func(r *runner) error {
		i := r.accountIndex(id)
		if i < 0 {
			return domain.ErrAccountInvalid
		}
		if a.changing[id] {
			return domain.ErrAccountBusy
		}
		old = r.Accounts[i].APIAccount
		if !remove && (!sameService(old, next) || old.EnvVar != "" && next.EnvVar == "" && key == "") {
			return domain.ErrAccountInvalid
		}
		a.changing[id] = true
		a.cancelJob(id)
		r.Accounts = slices.Clone(r.Accounts)
		r.Accounts[i].Busy = true
		r.publish()
		return nil
	}); err != nil {
		return err
	}
	reset := key != "" || old.EnvVar != next.EnvVar || old.ProjectID != next.ProjectID
	next.Enabled = old.Enabled && !reset
	var result error
	var previous string
	changeSecret := key != "" || old.EnvVar == "" && (remove || next.EnvVar != "")
	if changeSecret && old.EnvVar == "" {
		var err error
		previous, err = a.get(id)
		if err != nil && !credentials.NotFound(err) {
			result = domain.ErrAccountSecret
		}
	}
	if result == nil && changeSecret {
		if key != "" {
			if a.set(id, key) != nil {
				result = domain.ErrAccountSecret
			}
		} else if a.remove(id) != nil {
			result = domain.ErrAccountSecret
		}
	}
	changed := changeSecret && result == nil
	// Once the OS store changed, finish the matching database transaction even
	// if the editor has since closed.
	finish := context.Background()
	err := a.op(finish, func(r *runner) error {
		i := r.accountIndex(id)
		if i < 0 {
			return domain.ErrAccountInvalid
		}
		if result == nil {
			var writeErr error
			switch {
			case remove:
				writeErr = a.db.DeleteAccount(finish, id)
			case reset:
				writeErr = a.db.ResetAccount(finish, next)
			default:
				writeErr = a.db.SaveAccount(finish, next)
			}
			if writeErr != nil {
				if changed {
					// Keep the reservation until the previous key is back in
					// place. Publishing early would allow a refresh on the wrong key.
					return domain.ErrAccountStorage
				}
				result = domain.ErrAccountStorage
			}
		}
		delete(a.changing, id)
		r.Accounts = slices.Clone(r.Accounts)
		v := &r.Accounts[i]
		v.Busy = false
		switch {
		case result != nil:
			v.Error = result
		case remove:
			r.Accounts = slices.Delete(r.Accounts, i, i+1)
			delete(a.next, id)
		case reset:
			*v = domain.AccountView{APIAccount: next}
			delete(a.next, id)
		default:
			v.APIAccount = next
		}
		r.publish()
		return result
	})
	if err != nil && changed {
		var undo error
		if previous == "" {
			undo = a.remove(id)
		} else {
			undo = a.set(id, previous)
		}
		return a.op(finish, func(r *runner) error {
			delete(a.changing, id)
			r.Accounts = slices.Clone(r.Accounts)
			v := &r.Accounts[r.accountIndex(id)]
			v.Busy = false
			v.Error = err
			if undo != nil {
				// The credential no longer has a confirmed identity. Stop
				// automatic queries even if the database is still unavailable.
				v.Enabled = false
				v.Error = domain.ErrAccountSecret
				_ = a.db.SaveAccount(finish, v.APIAccount)
			}
			r.publish()
			return v.Error
		})
	}
	return err
}

func (a *Accounts) Refresh(ctx context.Context, id string) error {
	var job *accountJob
	if err := a.op(ctx, func(r *runner) error {
		i := r.accountIndex(id)
		if i < 0 {
			return domain.ErrAccountInvalid
		}
		if !r.Accounts[i].Enabled || a.active == nil {
			return domain.ErrAccountPaused
		}
		if r.Accounts[i].Busy {
			return domain.ErrAccountBusy
		}
		r.Accounts = slices.Clone(r.Accounts)
		job = a.start(r, i)
		r.publish()
		return nil
	}); err != nil {
		return err
	}
	select {
	case err := <-job.done:
		return err
	case <-ctx.Done():
		job.cancel()
		return ctx.Err()
	case <-a.engine.done:
		return domain.ErrAccountPaused
	}
}

func (a *Accounts) cancelJob(id string) {
	if job := a.jobs[id]; job != nil {
		delete(a.jobs, id)
		job.cancel()
		if job.done != nil {
			job.done <- domain.ErrAccountPaused
		}
	}
}

func (a *Accounts) start(r *runner, i int) *accountJob {
	v := &r.Accounts[i]
	v.Busy = true
	v.Error = nil
	account := v.APIAccount
	id := account.ID
	ctx, cancel := context.WithTimeout(a.active, 45*time.Second)
	previousTag, err := a.previousEnvTag(ctx, *v)
	job := &accountJob{cancel: cancel, done: make(chan error, 1)}
	a.jobs[id] = job
	a.next[id] = time.Now().Add(syncInterval)
	go func() {
		defer cancel()
		var report domain.APIReport
		if err == nil {
			report, err = a.query(ctx, account, "", previousTag)
		}
		_ = a.op(context.Background(), func(r *runner) error {
			// Paused, removed or superseded while fetching. Never reinsert cleared data.
			if a.jobs[id] != job {
				return nil
			}
			delete(a.jobs, id)
			if ctx.Err() != nil {
				err = ctx.Err()
			}
			if err == nil {
				if a.db.SaveReport(ctx, id, report) != nil {
					err = domain.ErrAccountStorage
				} else {
					report, err = a.read(ctx, id)
				}
			}
			r.Accounts = slices.Clone(r.Accounts)
			item := &r.Accounts[r.accountIndex(id)]
			item.Busy = false
			item.Error = err
			if err == nil {
				item.Report = report
			}
			r.publish()
			job.done <- err
			return nil
		})
	}()
	return job
}

func (a *Accounts) read(ctx context.Context, id string) (domain.APIReport, error) {
	since := time.Now().UTC().Truncate(24*time.Hour).AddDate(0, 0, -29)
	report, err := a.db.ReadReport(ctx, id, since.UnixMilli())
	if err != nil {
		return domain.APIReport{}, domain.ErrAccountStorage
	}
	return report, nil
}

func (r *runner) initAccounts(ctx context.Context) error {
	a := r.cloud
	if a == nil {
		return nil
	}
	list, err := a.db.ListAccounts(ctx)
	if err != nil {
		return domain.ErrAccountStorage
	}
	for _, account := range list {
		report, err := a.read(ctx, account.ID)
		r.Accounts = append(r.Accounts, domain.AccountView{APIAccount: account, Report: report, Error: err})
		if report.AtMS > 0 {
			a.next[account.ID] = time.UnixMilli(report.AtMS).Add(syncInterval)
		}
	}
	return nil
}

func (r *runner) reloadReports(ctx context.Context, cleared bool) {
	a := r.cloud
	if a == nil {
		return
	}
	r.Accounts = slices.Clone(r.Accounts)
	for i := range r.Accounts {
		v := &r.Accounts[i]
		if cleared {
			a.cancelJob(v.ID)
			v.Busy = a.changing[v.ID]
			v.Report = domain.APIReport{}
			v.Error = nil
			a.next[v.ID] = time.Now().Add(syncInterval)
		} else {
			v.Report, v.Error = a.read(ctx, v.ID)
		}
	}
}

func (r *runner) accountControls(ctx context.Context) {
	a := r.cloud
	if a == nil {
		return
	}
	paused := r.ai.Disabled || r.recording.MonitorOff&domain.AIMonitor != 0
	if paused && a.active != nil {
		a.stop()
		a.active = nil
		r.Accounts = slices.Clone(r.Accounts)
		for i := range r.Accounts {
			id := r.Accounts[i].ID
			a.cancelJob(id)
			r.Accounts[i].Busy = a.changing[id]
		}
	} else if !paused && a.active == nil {
		a.active, a.stop = context.WithCancel(ctx)
	}
}

func (r *runner) syncAccounts(now time.Time) {
	a := r.cloud
	if a == nil || a.active == nil {
		return
	}
	copied := false
	for i, v := range r.Accounts {
		if v.Enabled && !v.Busy && !now.Before(a.next[v.ID]) {
			if !copied {
				r.Accounts = slices.Clone(r.Accounts)
				copied = true
			}
			a.start(r, i)
		}
	}
}
