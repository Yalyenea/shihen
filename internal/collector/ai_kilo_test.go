package collector

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/plugins/sqlite"
)

func TestKiloMessageDB(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "kilo.db")
	t.Setenv("KILO_DB", path)
	db, err := sqlite.Open(ctx, path, sqlite.OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Execute(ctx, `CREATE TABLE message (id TEXT PRIMARY KEY,session_id TEXT,time_created INTEGER,data TEXT)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Execute(ctx, `INSERT INTO message VALUES('m1','private-marker',?,'{"role":"assistant","modelID":"family/fast","providerID":"kilo","time":{"completed":2000},"tokens":{"input":2,"output":3,"reasoning":1,"cache":{"read":4,"write":2}}}')`, time.Now().UnixMilli()); err != nil {
		t.Fatal(err)
	}
	pages := collectUsageFixture(t, newKilo(), nil)
	if len(pages) != 1 || len(pages[0].Usage) != 1 || len(pages[0].Cursors) != 1 {
		t.Fatal(pages)
	}
	u := pages[0].Usage[0]
	if u.Source != "ai:kilo" || u.Agent != "kilo" || u.Model != "fast" || *u.InputTokens != 8 || *u.OutputTokens != 4 || *u.ReasoningTokens != 1 {
		t.Fatal(u)
	}
	cur := pages[0].Cursors
	if cur[0].Source != "ai:kilo" || cur[0].StreamHash != "kilo:messages" || restoreMessageCursor("opencode", cur).LastID != "" {
		t.Fatal(cur)
	}
	if got := collectUsageFixture(t, newKilo(), cur); len(got) > 0 {
		t.Fatal("duplicate", got)
	}
}
