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

func TestDevinLocal(t *testing.T) {
	root := t.TempDir()
	cli := filepath.Join(root, "cli")
	desktop := filepath.Join(root, "Devin", "User", "acp-messages")
	legacy := filepath.Join(root, "Devin", "User", "acp-events")
	session := filepath.Join(cli, "sessions", "private-sess")
	for _, dir := range []string{session, desktop, legacy} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now().Truncate(time.Second)
	write := func(path, data string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	create := func(path string, sql ...string) {
		t.Helper()
		db, err := sqlite.Open(t.Context(), path, sqlite.OpenOptions{})
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		for _, q := range sql {
			if _, err := db.Execute(t.Context(), q); err != nil {
				t.Fatal(err)
			}
		}
	}
	create(filepath.Join(desktop, "opaque.db"),
		"CREATE TABLE meta(key TEXT PRIMARY KEY,value TEXT)",
		"CREATE TABLE messages(position INTEGER PRIMARY KEY,kind TEXT,payload TEXT)",
		`INSERT INTO meta VALUES('info','{"sessionId":"private-sess","model":"desktop"}')`,
		`INSERT INTO messages VALUES(0,'usage_update','{"cognition.ai/inputTokens":80,"cognition.ai/outputTokens":1}'),(1,'usage_update','{"cognition.ai/inputTokens":100,"cognition.ai/cachedReadTokens":35,"cognition.ai/outputTokens":7}')`)
	write(filepath.Join(legacy, "cloud.ndjson"), "{\"notification\":{\"sessionUpdate\":\"usage_update\",\"_meta\":{\"cognition.ai/acuAmount\":40}}}\n")
	reader := newDevinReader(nil)
	scan := func() []domain.Usage {
		t.Helper()
		var out []domain.Usage
		st, err := reader.scan(t.Context(), cli, root, now.Add(-time.Hour), func(e domain.Event) error {
			b, _ := json.Marshal(e)
			if strings.Contains(string(b), "private") {
				t.Fatal("leaked private data")
			}
			out = append(out, e.AI.Usage...)
			return nil
		})
		if err != nil || st.State != domain.Active {
			t.Fatal(st, err)
		}
		return out
	}
	first := scan()
	if len(first) != 1 || first[0].Model != "desktop" || *first[0].InputTokens != 100 || *first[0].CachedTokens != 35 || *first[0].OutputTokens != 8 || first[0].Requests != nil {
		t.Fatal(first)
	}
	if len(scan()) != 0 {
		t.Fatal("unchanged files scanned again")
	}
	write(filepath.Join(session, "meta.json"), `{"model":"adaptive","title":"private-title"}`)
	line := fmt.Sprintf(`{"kind":"node","at":%d.25,"node":{"id":8,"message":{"role":"assistant","content":"private","metadata":{"request_id":"private-id","generation_model":"swe","metrics":{"input_tokens":10,"cache_read_tokens":5,"cache_creation_tokens":3,"output_tokens":7}}}}}`, now.Unix())
	path := filepath.Join(session, "log.jsonl")
	write(path, line+"\n"+line[:20])
	rows := scan()
	if len(rows) != 1 || rows[0].EventID != first[0].EventID || rows[0].AtMS != now.UnixMilli()+250 || rows[0].Model != "swe" || *rows[0].InputTokens != 18 || *rows[0].CacheWriteTokens != 3 {
		t.Fatal(rows)
	}
	create(filepath.Join(cli, "sessions.db"),
		"CREATE TABLE sessions(id TEXT PRIMARY KEY,model TEXT)",
		"CREATE TABLE message_nodes(row_id INTEGER PRIMARY KEY,session_id TEXT,node_id INTEGER,chat_message TEXT,created_at INTEGER)",
		"INSERT INTO sessions VALUES('private-sess','legacy')",
		fmt.Sprintf(`INSERT INTO message_nodes VALUES(1,'private-sess',1,'{"role":"assistant","metadata":{"request_id":"private-id","metrics":{"input_tokens":10,"output_tokens":7}}}',%d)`, now.Unix()))
	if old := scan(); len(old) != 1 || old[0].EventID != rows[0].EventID || old[0].Model != "legacy" {
		t.Fatal(old)
	}
	write(filepath.Join(legacy, "other.ndjson"), `{"notification":{"sessionUpdate":"usage_update","metadata":{"generation_model":"legacy-acp","metrics":{"input_tokens":22,"output_tokens":13}}}}`+"\n")
	if got := scan(); len(got) != 1 || got[0].Model != "legacy-acp" || *got[0].InputTokens != 22 {
		t.Fatal(got)
	}
}

func TestDevinResumeAndDedup(t *testing.T) {
	r := newDevinReader(nil)
	now := time.Now()
	mk := func(id string) domain.Usage {
		return *r.record("one", "model", id, now, devinMetrics{Output: 2}, now.Add(-time.Hour))
	}
	var pages []*domain.AIPage
	emit := func(e domain.Event) error { pages = append(pages, e.AI); return nil }
	records := make([]domain.Usage, 257)
	for i := range records {
		records[i] = mk(fmt.Sprint(i))
	}
	if err := r.publish(records, false, emit); err != nil {
		t.Fatal(err)
	}
	if len(pages) != 2 || len(pages[0].Usage) != 256 || len(pages[1].Usage) != 1 {
		t.Fatal("invalid pages")
	}
	r = newDevinReader(pages[0].Cursors)
	if err := r.publish([]domain.Usage{mk("")}, true, emit); err != nil || len(pages) != 2 {
		t.Fatal("desktop rollup replaced authoritative data", err)
	}
	if err := r.publish([]domain.Usage{mk("1"), mk("0")}, false, emit); err != nil {
		t.Fatal(err)
	}
	if pages[2].Usage[1].EventID != pages[0].Usage[0].EventID || pages[2].Usage[0].EventID != pages[0].Usage[1].EventID {
		t.Fatal("request keys changed across restart")
	}
}
