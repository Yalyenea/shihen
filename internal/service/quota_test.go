package service

import (
	"context"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"shihen/internal/domain"
)

type quotaTestSource struct {
	testSource
	started chan string
	reply   chan domain.State
}

func (s quotaTestSource) WithQuotaRequests(requests <-chan struct{}) domain.Collector {
	return testSource{s.id, func(ctx context.Context, _ []domain.Cursor, emit func(domain.Event) error) error {
		for {
			select {
			case <-ctx.Done():
				return nil
			case <-requests:
				s.started <- s.id
				select {
				case <-ctx.Done():
					return nil
				case state := <-s.reply:
					if state == domain.Active {
						emit(domain.Event{AI: &domain.AIPage{Quotas: []domain.Quota{{AtMS: time.Now().UnixMilli(), Scope: "weekly", Remaining: new(32.)}}}})
					}
					emit(domain.Event{Status: &domain.Status{Capability: "quota", State: state}, QuotaRefreshed: true})
				}
			}
		}
	}}
}

func TestQuotaRequestScopeAndCommit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		db := new(testStore)
		started := make(chan string, 6)
		src := func(id string) quotaTestSource {
			return quotaTestSource{testSource: testSource{id: "ai:" + id}, started: started, reply: make(chan domain.State, 1)}
		}
		codex, agy, disabled := src("codex"), src("agy"), src("claude")
		e := New(db, []domain.Collector{codex, agy, disabled})
		e.SetAI(domain.AISettings{EnabledAgents: []string{"codex", "agy"}})
		if err := e.Start(t.Context()); err != nil {
			t.Fatal(err)
		}
		defer e.Shutdown(t.Context())
		synctest.Wait()
		e.RefreshQuotas(t.Context(), "codex")
		e.RefreshQuotas(t.Context(), "codex")
		busy := latest(t, e)
		if len(started) != 1 || <-started != codex.id || len(busy.QuotaSources) != 2 || !busy.QuotaSources[0].Refreshing || busy.QuotaSources[1].Refreshing {
			t.Fatal(busy.QuotaSources)
		}
		codex.reply <- domain.Active
		got := latest(t, e)
		if len(db.writes) != 1 || len(db.writes[0].AI.Quotas) != 1 || db.writes[0].AI.Quotas[0].Source != codex.id || got.HistoryRevision <= busy.HistoryRevision || got.QuotaSources[0].Refreshing || !busy.QuotaSources[0].Refreshing {
			t.Fatal("result not committed on completion", got.QuotaSources)
		}
		if got.History.Window.ToMS <= db.writes[0].AI.Quotas[0].AtMS {
			t.Fatal("fresh sample fell outside the live history window")
		}
		e.RefreshQuotas(t.Context(), "all")
		synctest.Wait()
		if len(started) != 2 {
			t.Fatal("wrong number of sources", len(started))
		}
		codex.reply <- domain.Error
		agy.reply <- domain.Active
		got = latest(t, e)
		if len(db.writes) != 2 || !slices.ContainsFunc(got.Status, func(s domain.Status) bool { return s.Source == codex.id && s.State == domain.Error }) {
			t.Fatal("partial failure dropped another agent", got.Status)
		}
		e.SetHistory(domain.HistorySettings{MonitorOff: domain.AIMonitor})
		if got = latest(t, e); len(got.QuotaSources) != 0 {
			t.Fatal(got.QuotaSources)
		}
		e.RefreshQuotas(t.Context(), "all")
		synctest.Wait()
		if len(started) != 2 {
			t.Fatal("queried disabled monitor")
		}
	})
}
