package collector

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/plugins/sqlite"
	"shihen/internal/domain"
)

func ledgerFixture(t *testing.T, path string, queries ...string) *sqlite.DB {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	db, err := sqlite.Open(t.Context(), path, sqlite.OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if _, err := db.Query(t.Context(), "PRAGMA journal_mode=WAL"); err != nil {
		t.Fatal(err)
	}
	for _, query := range queries {
		if _, err := db.Execute(t.Context(), query); err != nil {
			t.Fatal(err)
		}
	}
	return db
}

func fixtureLedger(t *testing.T, agent, root string, resume []domain.Cursor, rows *[]domain.Usage) *localLedger {
	s := newScanner(agent, "", resume)
	s.home = root
	return &localLedger{scanner: s, stamps: map[string]dbStamp{}, from: time.Now().Add(-90 * 24 * time.Hour), send: func(e domain.Event) error {
		data, err := json.Marshal(e)
		if err != nil || strings.Contains(string(data), "private") {
			t.Fatal("leaked source identifiers", err)
		}
		*rows = append(*rows, e.AI.Usage...)
		return nil
	}}
}

func TestHermesLedger(t *testing.T) {
	root := t.TempDir()
	start := time.Now().Unix() - 86400
	db := ledgerFixture(t, filepath.Join(root, "profiles", "private-profile", "state.db"),
		"CREATE TABLE sessions(id TEXT PRIMARY KEY,started_at REAL,input_tokens INTEGER)",
		fmt.Sprintf("INSERT INTO sessions VALUES('private-session',%d,900)", start),
		"CREATE TABLE session_model_usage(session_id TEXT,model TEXT,billing_provider TEXT,first_seen REAL,last_seen REAL,input_tokens INTEGER,output_tokens INTEGER,cache_read_tokens INTEGER,cache_write_tokens INTEGER,reasoning_tokens INTEGER,api_call_count INTEGER,estimated_cost_usd REAL)",
		`INSERT INTO session_model_usage VALUES ('private-session','model','api',NULL,NULL,11,10,30,7,4,1,0.005),('private-session','model','api',NULL,NULL,3,5,2,1,1,1,0.001)`)
	var rows []domain.Usage
	l := fixtureLedger(t, "hermes", root, nil, &rows)
	if err := scanHermes(t.Context(), l); err != nil || len(rows) != 1 {
		t.Fatal(err, len(rows))
	}
	u := rows[0]
	if *u.InputTokens != 54 || *u.OutputTokens != 15 || *u.ReasoningTokens != 5 || *u.CacheWriteTokens != 8 || *u.CachedTokens != 32 || *u.Requests != 2 || *u.EstimatedUSDMicros != 6000 || u.AtMS != start*1000 {
		t.Fatal(u)
	}
	var resume []domain.Cursor
	for _, cur := range l.cursors {
		resume = append(resume, cur)
	}
	l = fixtureLedger(t, "hermes", root, resume, &rows)
	if err := scanHermes(t.Context(), l); err != nil || len(rows) != 1 {
		t.Fatal("replayed on restart", err, len(rows))
	}
	if _, err := db.Execute(t.Context(), "UPDATE session_model_usage SET input_tokens=input_tokens+2,last_seen=?,api_call_count=api_call_count+1,estimated_cost_usd=estimated_cost_usd+0.001 WHERE input_tokens=11", start+80000); err != nil {
		t.Fatal(err)
	}
	if err := scanHermes(t.Context(), l); err != nil || len(rows) != 2 {
		t.Fatal(err, len(rows))
	}
	delta := rows[1]
	if *delta.InputTokens != 2 || *delta.OutputTokens != 0 || *delta.Requests != 1 || delta.AtMS != (start+80000)*1000 || delta.EventID == u.EventID || *delta.EstimatedUSDMicros != 1000 {
		t.Fatal(delta)
	}
}

func TestHermesLongSessionBaseline(t *testing.T) {
	root := t.TempDir()
	now := time.Now().Unix()
	db := ledgerFixture(t, filepath.Join(root, "state.db"),
		"CREATE TABLE sessions(id TEXT PRIMARY KEY,started_at REAL)",
		"INSERT INTO sessions VALUES('long',1)",
		"CREATE TABLE session_model_usage(session_id TEXT,model TEXT,billing_provider TEXT,first_seen REAL,last_seen REAL,input_tokens INTEGER,output_tokens INTEGER,cache_read_tokens INTEGER,cache_write_tokens INTEGER,reasoning_tokens INTEGER,api_call_count INTEGER,estimated_cost_usd REAL)",
		fmt.Sprintf("INSERT INTO session_model_usage VALUES('long','model','api',1,%d,500,100,0,0,0,5,0)", now))
	var rows []domain.Usage
	l := fixtureLedger(t, "hermes", root, nil, &rows)
	if err := scanHermes(t.Context(), l); err != nil || len(rows) != 0 || len(l.cursors) != 1 {
		t.Fatal("initial baseline", err, len(rows), len(l.cursors))
	}
	if _, err := db.Execute(t.Context(), "UPDATE session_model_usage SET output_tokens=120,api_call_count=6"); err != nil {
		t.Fatal(err)
	}
	if err := scanHermes(t.Context(), l); err != nil || len(rows) != 1 || *rows[0].InputTokens != 0 || *rows[0].OutputTokens != 20 {
		t.Fatal("new usage", err, len(rows))
	}
}
