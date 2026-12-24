package collector

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

func TestQwenUsage(t *testing.T) {
	home := t.TempDir()
	now := time.Now()
	dir := filepath.Join(home, ".qwen/projects/private-marker/chats")
	row := func(role, id, session string, total int) string {
		return fmt.Sprintf(`{"type":%q,"model":"qwen3-plus","uuid":%q,"sessionId":%q,"timestamp":%q,"usageMetadata":{"promptTokenCount":10,"cachedContentTokenCount":9,"candidatesTokenCount":7,"thoughtsTokenCount":4,"totalTokenCount":%d}}`+"\n", role, id, session, now.Format(time.RFC3339Nano), total)
	}
	writeLog(t, filepath.Join(dir, "a.jsonl"), row("assistant", "id1", "a", 17)+row("assistant", "id2", "a", 21)+row("user", "id3", "a", 17))
	writeLog(t, filepath.Join(dir, "b.jsonl"), row("assistant", "id1", "b", 17))
	pages := scanPages(t, newScanner("qwen", home, nil), startDay(now))
	if len(pages) != 2 || len(pages[0].Usage) != 2 || len(pages[1].Usage) != 1 {
		t.Fatal(pages)
	}
	a, b := pages[0].Usage[0], pages[0].Usage[1]
	if a.Agent != "qwen" || *a.InputTokens != 10 || *a.CachedTokens != 9 || *a.OutputTokens != 7 || *b.OutputTokens != 11 || *b.ReasoningTokens != 4 || a.EventID != pages[1].Usage[0].EventID {
		t.Fatal(a, b)
	}
}

func TestQwenPartialUsage(t *testing.T) {
	row := []byte(`{"type":"assistant","uuid":"one","timestamp":"2026-10-01T10:00:01Z","usageMetadata":{"candidatesTokenCount":5}}`)
	u := new(checkpoint).qwen(row, time.Time{}, 0)
	if u == nil || u.InputTokens != nil || u.CachedTokens != nil || *u.OutputTokens != 5 {
		t.Fatal(u)
	}
}
