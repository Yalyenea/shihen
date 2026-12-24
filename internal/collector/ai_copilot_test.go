package collector

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"shihen/internal/domain"
)

func TestCopilotLedger(t *testing.T) {
	root := t.TempDir()
	date := time.Now().UTC().Truncate(time.Second)
	db := ledgerFixture(t, filepath.Join(root, "session-store.db"),
		"CREATE TABLE assistant_usage_events(id INTEGER PRIMARY KEY,session_id TEXT,model TEXT,copilot_usage_model TEXT,input_tokens INTEGER,output_tokens INTEGER,cache_read_tokens INTEGER,cache_write_tokens INTEGER,reasoning_tokens INTEGER,created_at TEXT,token_details_json TEXT)",
		fmt.Sprintf(`INSERT INTO assistant_usage_events VALUES(1,'private-a','auto','model',100,7,40,3,0,'%s',NULL),(2,'private-b','auto','other',80,10,20,5,3,'%s','[{"tokenType":"output","tokenCount":10}]')`, date.Format(time.DateTime), date.Format(time.DateTime)))
	path := filepath.Join(root, "session-state", "private-a", "events.jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	line := func(i int) string {
		return fmt.Sprintf(`{"type":"session.usage_record","id":"private-event-%d","timestamp":"%s","data":{"usage":{"model":"model","inputTokens":100,"outputTokens":7,"cacheReadTokens":40,"cacheWriteTokens":3,"reasoningTokens":2,"cost":4,"copilotUsage":{"tokenDetails":[{"tokenType":"reasoning","tokenCount":2}]}}}}`+"\n", i, date.Format(time.RFC3339))
	}
	write := func(content string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(line(1) + line(2)[:20])
	var rows []domain.Usage
	l := fixtureLedger(t, "copilot", root, nil, &rows)
	if err := scanCopilot(t.Context(), l); err != nil || len(rows) != 2 {
		t.Fatal(err, len(rows))
	}
	a, b := rows[0], rows[1]
	if *a.InputTokens != 100 || *a.OutputTokens != 9 || *a.CacheWriteTokens != 3 || *a.CachedTokens != 40 || a.EstimatedUSDMicros != nil || b.Model != "other" || *b.OutputTokens != 10 || *b.ReasoningTokens != 3 {
		t.Fatal(a, b)
	}
	var resume []domain.Cursor
	for _, c := range l.cursors {
		resume = append(resume, c)
	}
	l = fixtureLedger(t, "copilot", root, resume, &rows)
	write(line(1) + line(2))
	if _, err := db.Execute(t.Context(), `INSERT INTO assistant_usage_events VALUES(3,'private-a','auto','model',100,7,40,3,0,?,NULL)`, date.Format(time.DateTime)); err != nil {
		t.Fatal(err)
	}
	if err := scanCopilot(t.Context(), l); err != nil || len(rows) != 3 || rows[2].EventID == a.EventID {
		t.Fatal("resume or mirror dedup", err, len(rows))
	}
}
