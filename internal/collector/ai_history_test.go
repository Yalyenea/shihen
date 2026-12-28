package collector

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"shihen/internal/domain"

	"github.com/klauspost/compress/zstd"
)

func TestCodexCompressedHistory(t *testing.T) {
	home := t.TempDir()
	old := time.Now().AddDate(0, -8, 0)
	path := filepath.Join(home, ".codex", "sessions", old.Format("2006/01/02"), "rollout-old.jsonl")
	data := fmt.Sprintf(`{"type":"event_msg","timestamp":%q,"payload":{"type":"token_count","info":{"last_token_usage":{"input_tokens":52,"output_tokens":12}}}}`+"\n", old.Format(time.RFC3339))
	writeLog(t, path, data)
	s := newScanner("codex", home, nil)
	pages := scanPages(t, s, usageStart)
	if len(pages) != 1 || len(pages[0].Usage) != 1 {
		t.Fatal(pages)
	}
	enc, err := zstd.NewWriter(nil)
	if err != nil {
		t.Fatal(err)
	}
	defer enc.Close()
	compressed := filepath.Join(home, ".codex", "archived_sessions", filepath.Base(path)+".zst")
	writeLog(t, compressed, string(enc.EncodeAll([]byte(strings.TrimSuffix(data, "\n")), nil)))
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	again := scanPages(t, newScanner("codex", home, pages[0].Cursors), usageStart)
	if len(again) != 1 || len(again[0].Usage) != 1 || again[0].Usage[0].EventID != pages[0].Usage[0].EventID {
		t.Fatal("compression changed the event ID")
	}
	var saved checkpoint
	if json.Unmarshal([]byte(again[0].Cursors[0].Generation), &saved) != nil || !saved.ZstdComplete || saved.Session != "" || saved.Total != nil || saved.Salt != s.salt {
		t.Fatal("completed archive retained parser state or lost its identity")
	}
	if got := scanPages(t, newScanner("codex", home, again[0].Cursors), usageStart); len(got) != 0 {
		t.Fatal("replayed compressed session")
	}
}

func TestLargeCodexMessagesKeepCursorOffsets(t *testing.T) {
	body := strings.Repeat("x", 1024)
	for _, head := range []string{
		`{"type":"response_item","payload":{"type":"function_call_output","output":"`,
		`{"timestamp":"2026-12-01T00:00:00Z","type":"event_msg","payload":{"type":"user_message","message":"`,
	} {
		msg := head + body + `"}}` + "\n"
		record := `{"payload":{"type":"token_count","unrelated":"` + body + `"},"type":"event_msg"}` + "\n"
		r := bufio.NewReaderSize(strings.NewReader(msg+record+msg[:len(msg)-1]), 128)
		if b, n, err := transcriptLine(r, true); err != nil || n != int64(len(msg)) || b != nil {
			t.Fatal("large message retained or cursor drifted", len(b), n, err)
		}
		if b, n, err := transcriptLine(r, true); err != nil || n != int64(len(record)) || string(b) != record {
			t.Fatal("lost accounting record after message", len(b), n, err)
		}
		if _, _, err := transcriptLine(r, true); err != io.EOF {
			t.Fatal("advanced over partial tail", err)
		}
	}
}

func TestClaudeOldCursorAndDailyCache(t *testing.T) {
	home := t.TempDir()
	date := time.Now().AddDate(-1, 0, 0)
	path := filepath.Join(home, ".claude", "projects", "example", "session.jsonl")
	writeLog(t, path, fmt.Sprintf(`{"type":"assistant","timestamp":%q,"message":{"id":"example","usage":{"input_tokens":1,"output_tokens":2}}}`+"\n", date.Format(time.RFC3339)))
	s := newScanner("claude", home, nil)
	old := scanPages(t, s, date.Add(time.Hour))
	if len(old) != 1 || len(old[0].Usage) > 0 {
		t.Fatal(old)
	}
	cursors := old[0].Cursors
	var c checkpoint
	if err := json.Unmarshal([]byte(cursors[0].Generation), &c); err != nil {
		t.Fatal(err)
	}
	c.UsageVersion = 1
	gen, _ := json.Marshal(c)
	cursors[0].Generation = string(gen)
	if err := os.Chtimes(path, date, date); err != nil {
		t.Fatal(err)
	}
	got := scanPages(t, newScanner("claude", home, cursors), usageStart)
	if len(got) != 1 || len(got[0].Usage) != 1 {
		t.Fatal("old cursor was not backfilled")
	}
	writeLog(t, filepath.Join(home, ".claude", "stats-cache.json"), fmt.Sprintf(`{"dailyModelTokens":[{"date":%q,"tokensByModel":{"sonnet":42,"Pro/example/model-2.5":18,"/path":3,"invalid name":2}}]}`, date.Format(time.DateOnly)))
	var rows []domain.AIDaily
	ok, err := s.claudeDaily(func(e domain.Event) error { rows = append(rows, e.AI.Daily...); return nil })
	totals := map[string]int64{}
	for _, row := range rows {
		totals[row.Model] = row.Tokens
	}
	if err != nil || !ok || len(rows) != 3 || totals["sonnet"] != 42 || totals["Pro/example/model-2.5"] != 18 || totals["unknown"] != 5 {
		t.Fatal(err, rows)
	}
}
