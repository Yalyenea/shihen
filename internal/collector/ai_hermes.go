package collector

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/egoist/mygo/plugins/sqlite"
	"shihen/internal/domain"
)

// Both local ledgers update SQLite in place. Do not reopen an unchanged
// database, but include uncheckpointed WAL updates in the change detector.
type localLedger struct {
	*scanner
	stamps  map[string]dbStamp
	from    time.Time
	send    func(domain.Event) error
	sendErr error
	found   bool
}

func newLedger(agent, env string, scan func(context.Context, *localLedger) error) source {
	id := "ai:" + agent
	return source{id, func(ctx context.Context, resume []domain.Cursor, emit func(domain.Event) error) error {
		home, err := os.UserHomeDir()
		if err != nil {
			return waitStatus(ctx, emit, status(id, "usage", domain.Unsupported))
		}
		s := newScanner(agent, home, resume)
		if dir := os.Getenv(env); filepath.IsAbs(dir) {
			s.home = dir
		}
		l := &localLedger{scanner: s, stamps: make(map[string]dbStamp), send: emit}
		h := health{}
		return poll(ctx, 15*time.Second, func() error {
			l.from = startDay(time.Now()).AddDate(0, 0, -89)
			l.found = false
			err := scan(ctx, l)
			if l.sendErr != nil {
				return l.sendErr
			}
			st := status(id, "usage", domain.Active)
			switch {
			case errors.Is(err, os.ErrPermission):
				st = usageDenied(id)
			case err != nil:
				st.State, st.Detail = domain.Error, "session_read"
			case !l.found:
				st.State, st.Detail = domain.Unsupported, "no_sessions"
			}
			return h.report(emit, st)
		})
	}}
}

func (l *localLedger) database(ctx context.Context, path string, read func(*sqlite.DB) error) error {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return nil
	}
	wal, err := os.Lstat(path + "-wal")
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if wal != nil && !wal.Mode().IsRegular() {
		return nil
	}
	stamp := dbStamp{info, wal, l.from.UnixMilli()}
	if l.stamps[path].matches(stamp) {
		l.found = true
		return nil
	}
	db, err := sqlite.Open(ctx, path, sqlite.OpenOptions{ReadOnly: true, BusyTimeout: time.Second})
	if err != nil {
		return err
	}
	defer db.Close()
	err = read(db)
	if err == nil {
		l.stamps[path] = stamp
		l.found = true
	}
	return err
}

func (l *localLedger) emit(page domain.AIPage) error {
	if len(page.Usage) == 0 && len(page.Cursors) == 0 {
		return nil
	}
	if l.sendErr == nil {
		l.sendErr = l.send(domain.Event{AI: &page})
	}
	if l.sendErr != nil {
		return l.sendErr
	}
	for _, cur := range page.Cursors {
		l.cursors[cur.StreamHash] = cur
	}
	return nil
}

func newHermes() source { return newLedger("hermes", "HERMES_HOME", scanHermes) }

func scanHermes(ctx context.Context, l *localLedger) error {
	profiles := filepath.Join(l.home, "profiles")
	dirs := []string{l.home}
	entries, err := os.ReadDir(profiles)
	if errors.Is(err, os.ErrNotExist) {
		err = nil
	}
	for _, entry := range entries {
		if entry.IsDir() {
			dirs = append(dirs, filepath.Join(profiles, entry.Name()))
		}
	}
	failed := err
	for _, dir := range dirs {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err := l.database(ctx, filepath.Join(dir, "state.db"), func(db *sqlite.DB) error {
			return l.hermesRows(ctx, db, dir)
		}); err != nil {
			failed = err
		}
	}
	return failed
}

type hermesTotals struct {
	Salt                                         string
	Input, Output, Read, Write, Reasoning, Calls int64
	Cost                                         float64
}

func (l *localLedger) hermesRows(ctx context.Context, db *sqlite.DB, dir string) error {
	// Main-loop and auxiliary calls occupy separate rows. Sum them once
	// without adding the overlapping totals in the sessions table.
	rows, err := db.Query(ctx, `SELECT u.session_id,u.model,u.billing_provider,
 CAST(1000*MIN(coalesce(u.first_seen,s.started_at)) AS INTEGER),
 CAST(1000*MAX(coalesce(u.last_seen,u.first_seen,s.started_at)) AS INTEGER),
 sum(u.input_tokens),sum(u.output_tokens),sum(u.cache_read_tokens),sum(u.cache_write_tokens),
 sum(u.reasoning_tokens),sum(u.api_call_count),cast(sum(u.estimated_cost_usd) as real)
 FROM session_model_usage u JOIN sessions s ON s.id=u.session_id
 GROUP BY u.session_id,u.model,u.billing_provider
 HAVING MAX(coalesce(u.last_seen,u.first_seen,s.started_at))>=?`, l.from.Unix())
	if err != nil {
		return err
	}
	c := checkpoint{Salt: l.salt}
	var page domain.AIPage
	for _, row := range rows.Values {
		sid, _ := row[0].(string)
		model, _ := row[1].(string)
		provider, _ := row[2].(string)
		if sid == "" || model == "" {
			continue
		}
		var nums [8]int64
		for i, v := range row[3:11] {
			n, ok := v.(int64)
			if !ok || n < 0 {
				return os.ErrInvalid
			}
			nums[i] = n
		}
		if slices.Max(nums[2:]) > 1e12 {
			continue
		}
		cost, _ := row[11].(float64)
		next := hermesTotals{l.salt, nums[2], nums[3], nums[4], nums[5], nums[6], nums[7], cost}
		c.Session = c.hash("session", dir, sid)
		key := c.hash("totals", c.Session, model, provider)
		var prev hermesTotals
		if cur, ok := l.cursors[key]; ok {
			if err := json.Unmarshal([]byte(cur.Generation), &prev); err != nil {
				return err
			}
		}
		// Initial history has only aggregate timestamps. Subsequent changes
		// belong to the latest activity, not the original session's start.
		at := nums[0]
		if prev.Salt != "" {
			at = nums[1]
		}
		read, write := next.Read-prev.Read, next.Write-prev.Write
		reason, calls := next.Reasoning-prev.Reasoning, next.Calls-prev.Calls
		fresh := next.Input - prev.Input
		t := tokens{Input: fresh + read + write, Cached: read, Output: next.Output - prev.Output}
		if min(fresh, read, write, reason, calls) < 0 || !t.valid() || t == (tokens{}) {
			continue
		}
		gen, err := json.Marshal(next)
		if err != nil {
			return err
		}
		event := c.hash(key, string(gen))
		u := c.usage("hermes", modelName(provider), model, event, time.UnixMilli(at), t)
		if write > 0 {
			u.CacheWriteTokens = new(write)
		}
		if reason > 0 && reason <= t.Output {
			u.ReasoningTokens = new(reason)
		}
		if calls > 0 {
			u.Requests = new(calls)
		}
		if delta := next.Cost - prev.Cost; delta > 0 && delta < math.MaxInt64/1e6 {
			u.EstimatedUSDMicros = new(int64(math.Round(delta * 1e6)))
		}
		// A long-running session may predate our import window. Save its
		// baseline without importing old tokens so the next delta is visible.
		if at >= l.from.UnixMilli() {
			page.Usage = append(page.Usage, u)
		}
		page.Cursors = append(page.Cursors, domain.Cursor{Source: l.source, StreamHash: key, Generation: string(gen), UpdatedMS: time.Now().UnixMilli()})
		if len(page.Cursors) >= 256 {
			if err := l.emit(page); err != nil {
				return err
			}
			page = domain.AIPage{}
		}
	}
	return l.emit(page)
}
