package collector

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"shihen/internal/domain"
)

func collectUsageFixture(t *testing.T, source source, resume []domain.Cursor) []domain.AIPage {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	var pages []domain.AIPage
	err := source.Run(ctx, resume, func(e domain.Event) error {
		if e.Status != nil {
			if e.Status.State != domain.Active {
				t.Fatal(*e.Status)
			}
			cancel()
		}
		if e.AI != nil {
			data, err := json.Marshal(e.AI)
			if err != nil || strings.Contains(string(data), "private-marker") {
				t.Fatal("raw field retained", err)
			}
			pages = append(pages, *e.AI)
		}
		return nil
	})
	if err != nil || ctx.Err() != context.Canceled {
		t.Fatal(err, ctx.Err())
	}
	return pages
}

func TestClineDocuments(t *testing.T) {
	home := t.TempDir()
	for _, env := range []string{"HOME", "USERPROFILE", "APPDATA", "XDG_CONFIG_HOME"} {
		t.Setenv(env, home)
	}
	t.Setenv("CLINE_SESSION_DATA_DIR", filepath.Join(home, "sdk"))
	now := time.Now().UnixMilli()
	sdk := filepath.Join(home, "sdk", "private-marker", "child.messages.json")
	task := filepath.Join(home, ".vscode-server", "data", "User", "globalStorage", "saoudrizwan.claude-dev", "tasks", "private-marker", "ui_messages.json")
	session := func(n int) string {
		return fmt.Sprintf(`{"sessionId":"private-marker","messages":[
 {"id":"private-marker","role":"assistant","ts":%d,"content":"private-marker","modelInfo":{"id":"family/fast","provider":"gateway"},"metrics":{"inputTokens":10,"outputTokens":%d,"cacheReadTokens":3,"cacheWriteTokens":1,"cost":0.15}},
 {"id":"two","role":"user","ts":%d,"metrics":{"inputTokens":7}}]}`, now, n, now)
	}
	writeLog(t, sdk, session(5))
	writeLog(t, task, fmt.Sprintf(`[{"type":"say","say":"api_req_started","ts":%d,"text":"{\"request\":\"private-marker\",\"tokensIn\":6,\"tokensOut\":5,\"cacheReads\":3,\"cacheWrites\":1}"}]`, now))
	pages := collectUsageFixture(t, newCline(), nil)
	if len(pages) != 2 {
		t.Fatal(pages)
	}
	var cursors []domain.Cursor
	for i, p := range pages {
		if len(p.Usage) != 1 || len(p.Cursors) != 1 {
			t.Fatal(p)
		}
		u := p.Usage[0]
		if u.Agent != "cline" || u.AtMS != now || *u.InputTokens != 10 || *u.OutputTokens != 5 || *u.CachedTokens != 3 || *u.CacheWriteTokens != 1 {
			t.Fatal(u)
		}
		if i == 0 && (u.Provider != "gateway" || u.Model != "fast" || *u.EstimatedUSDMicros != 150000 || u.Requests != nil) {
			t.Fatal(u)
		}
		cursors = append(cursors, p.Cursors...)
	}
	if got := collectUsageFixture(t, newCline(), cursors); len(got) != 0 {
		t.Fatal("replayed", got)
	}
	if err := os.WriteFile(sdk, []byte(session(42)), 0600); err != nil {
		t.Fatal(err)
	}
	changed := collectUsageFixture(t, newCline(), cursors)
	if len(changed) != 1 || len(changed[0].Usage) != 1 || changed[0].Usage[0].EventID != pages[0].Usage[0].EventID || *changed[0].Usage[0].OutputTokens != 42 {
		t.Fatal(changed)
	}
}

func TestAmpLocalThread(t *testing.T) {
	data := t.TempDir()
	t.Setenv("XDG_DATA_HOME", data)
	now := time.Now().Format(time.RFC3339Nano)
	file := filepath.Join(data, "amp", "threads", "T-private-marker.json")
	writeLog(t, file, fmt.Sprintf(`{"id":"private-marker","usageLedger":{"events":[
 {"timestamp":%q,"model":"fast","tokens":{"input":7,"output":2,"cacheReadInputTokens":9,"cacheCreationInputTokens":1},"toMessageId":4},
 {"model":"fast","tokens":{"input":3}}]},
 "messages":[{"messageId":4,"role":"assistant","usage":{"timestamp":%q,"model":"fast","inputTokens":7,"outputTokens":2,"cacheReadInputTokens":9,"cacheCreationInputTokens":1}}]}`, now, now))
	p := collectUsageFixture(t, newAmp(), nil)
	if len(p) != 1 || len(p[0].Usage) != 1 {
		t.Fatal(p)
	}
	u := p[0].Usage[0]
	if u.Agent != "amp" || *u.InputTokens != 17 || *u.OutputTokens != 2 || *u.CachedTokens != 9 || *u.CacheWriteTokens != 1 {
		t.Fatal(u)
	}
}
