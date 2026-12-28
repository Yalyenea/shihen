package storage

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/plugins/sqlite"
	"shihen/internal/domain"
)

func TestStorageAlertsV15UpgradeAndClear(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "history.db")
	old, err := sqlite.Open(ctx, path, sqlite.OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for i, sql := range migrations[:15] {
		if err := execMigration(ctx, old, sql, i+1); err != nil {
			t.Fatal(err)
		}
	}
	for _, sql := range []string{
		"INSERT INTO ai_space VALUES(100,'codex',1),(200,'codex',2)",
		"INSERT INTO ai_alert VALUES(100,'codex','growth',100,1,'',0),(100,'codex','disk',200,2,'',0)",
	} {
		if _, err := old.Execute(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}
	s := openTest(t, path)
	active, err := s.LastStorageAlerts(ctx, 0)
	if err != nil || len(active) != 1 || active[0].Kind != domain.AgentDisk {
		t.Fatal(active, err)
	}
	if err := s.Write(ctx, domain.Batch{AgentReadings: []domain.AgentReading{{Agent: "codex", AtMS: 300, Bytes: 3}}}); err != nil {
		t.Fatal(err)
	}
	if a, err := s.LastStorageAlerts(ctx, 0); err != nil || len(a) != 1 {
		t.Fatal("scan did not evaluate this rule", a, err)
	}
	backup, err := s.Backup(ctx, "manual")
	if err != nil {
		t.Fatal(err)
	}
	active[0].Resolved = true
	if err := s.Write(ctx, domain.Batch{AgentAlerts: active}); err != nil {
		t.Fatal(err)
	}
	if a, err := s.LastStorageAlerts(ctx, 0); err != nil || len(a) != 0 {
		t.Fatal("reopened resolved alert", a, err)
	}
	if err := s.Clear(ctx, "ai"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Restore(ctx, backup, "ai"); err != nil {
		t.Fatal(err)
	}
	if a, err := s.LastStorageAlerts(ctx, 0); err != nil || len(a) != 0 {
		t.Fatal("restore rearmed historical alerts", a, err)
	}
	if h, err := s.Read(ctx, domain.Window{FromMS: 1, ToMS: 400, Location: time.UTC}); err != nil || len(h.AgentAlerts) != 2 {
		t.Fatal("lost historical events", h.AgentAlerts, err)
	}
}

func TestAgentResourceHistory(t *testing.T) {
	ctx := t.Context()
	s := openTest(t, ":memory:")
	p := domain.AgentReading{AtMS: 3000, Agent: "codex", Bytes: 12 << 30}
	e := domain.AgentAlert{Agent: "codex", Kind: domain.AgentCPU, StartMS: 2000, EndMS: 5000, Peak: 51.7, Process: "node", ProcessValue: 40.5}
	b := domain.Batch{AgentReadings: []domain.AgentReading{p}, AgentAlerts: []domain.AgentAlert{e}}
	if err := s.Write(ctx, b); err != nil {
		t.Fatal(err)
	}
	e.EndMS = 9000
	if err := s.Write(ctx, domain.Batch{AgentAlerts: []domain.AgentAlert{e}}); err != nil {
		t.Fatal(err)
	}
	// A late batch cannot truncate an occurrence already stored.
	if err := s.Write(ctx, b); err != nil {
		t.Fatal(err)
	}
	read := func() []domain.AgentAlert {
		h, err := s.Read(ctx, domain.Window{FromMS: 7000, ToMS: 10000, Location: time.UTC})
		if err != nil {
			t.Fatal(err)
		}
		return h.AgentAlerts
	}
	if events := read(); len(events) != 1 || events[0] != e {
		t.Fatal(events)
	}
	if rows, err := s.ReadAgentSpace(ctx, 2000); err != nil || len(rows) != 1 || rows[0] != p {
		t.Fatal(rows, err)
	}
	if err := s.Prune(ctx, 6000); err != nil {
		t.Fatal(err)
	}
	if rows, err := s.ReadAgentSpace(ctx, 0); err != nil || len(rows) != 0 || len(read()) != 1 {
		t.Fatal(rows, err)
	}
	if err := s.Clear(ctx, "ai"); err != nil || len(read()) != 0 {
		t.Fatal(err)
	}
}
