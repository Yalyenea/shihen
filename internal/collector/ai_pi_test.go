package collector

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"shihen/internal/domain"
)

func TestPiUsageOperationsAndReplay(t *testing.T) {
	home := t.TempDir()
	now := time.Now()
	from := startDay(now)
	path := filepath.Join(home, ".pi/agent/sessions/work/project.jsonl")
	log := strings.ReplaceAll(`{"type":"session","id":"private-marker"}
{"type":"message","id":"a","timestamp":"NOW","message":{"role":"assistant","responseId":"reply","model":"o3","provider":"openai","usage":{"input":9,"output":2,"reasoning":1,"cost":{"total":0.0000127}}}}
{"type":"message","id":"b","timestamp":"NOW","message":{"role":"toolResult","content":"private-marker","usage":{"input":1,"cacheRead":2,"cacheWrite":3,"output":4,"cost":{"total":0}}}}
{"type":"compaction","id":"c","timestamp":"NOW","summary":"private-marker","tokensBefore":12345,"usage":{"input":5,"output":1}}
{"type":"branch_summary","id":"d","timestamp":"NOW","summary":"private-marker","usage":{"input":6,"cost":{"total":-2}}}
{"type":"usage","id":"e","timestamp":"NOW","kind":"extension","provider":"deepseek","model":"m","usage":{"cacheRead":12,"cost":{"total":0.125}}}
{"type":"compaction","id":"f","timestamp":"NOW","tokensBefore":12345}
{"type":"message","id":"g","timestamp":"NOW","message":{"role":"user","usage":{"input":9}}}
{"type":"context_edit","id":"h","timestamp":"NOW","usage":{"input":9}}
`, "NOW", now.Format(time.RFC3339Nano))
	writeLog(t, path, log)
	old := checkpoint{Salt: strings.Repeat("a", 32), UsageVersion: 1}
	generation, err := json.Marshal(old)
	if err != nil {
		t.Fatal(err)
	}
	legacy := domain.Cursor{Source: "ai:pi", StreamHash: old.hash("ai:pi", "project.jsonl"), Position: int64(len(log)), Generation: string(generation)}
	pages := scanPages(t, newScanner("pi", home, []domain.Cursor{legacy}), from)
	if len(pages) != 1 || len(pages[0].Usage) != 5 {
		t.Fatal(pages)
	}
	rows := pages[0].Usage
	if rows[0].EventID != old.hash("response", "openai", "reply") || *rows[0].EstimatedUSDMicros != 13 || *rows[0].Requests != 1 || *rows[0].OutputTokens != 2 {
		t.Fatal("replayed assistant", rows[0])
	}
	if *rows[1].InputTokens != 6 || *rows[1].EstimatedUSDMicros != 0 || *rows[2].InputTokens != 5 || rows[2].EstimatedUSDMicros != nil || rows[3].EstimatedUSDMicros != nil {
		t.Fatal("summary usage", rows)
	}
	for _, u := range rows[1:4] {
		if u.Requests != nil || u.Model != "unknown" || u.Provider != "unknown" {
			t.Fatal("misattributed operation", u)
		}
	}
	if u := rows[4]; u.Provider != "deepseek" || u.Model != "m" || *u.InputTokens != 12 || *u.EstimatedUSDMicros != 125000 {
		t.Fatal("standalone usage", u)
	}
	if got := scanPages(t, newScanner("pi", home, pages[0].Cursors), from); len(got) != 0 {
		t.Fatal("replayed again", got)
	}
}

func TestPiAgentDirectory(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("PI_CODING_AGENT_DIR", "~/custom")
	row := fmt.Sprintf(`{"type":"usage","id":"1","timestamp":%q,"provider":"anthropic","model":"x","usage":{"input":17}}`+"\n", time.Now().Format(time.RFC3339Nano))
	writeLog(t, filepath.Join(home, "custom/sessions/work/session.jsonl"), row)
	stop := errors.New("end of test")
	err := newAI("pi").Run(t.Context(), nil, func(ev domain.Event) error {
		if ev.AI == nil || len(ev.AI.Usage) != 1 || *ev.AI.Usage[0].InputTokens != 17 {
			t.Fatalf("unexpected custom-root event: %+v", ev)
		}
		return stop
	})
	if !errors.Is(err, stop) {
		t.Fatal(err)
	}
}
