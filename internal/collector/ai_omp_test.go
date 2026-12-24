package collector

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

func TestOhMyPiForkAndSubagent(t *testing.T) {
	home := t.TempDir()
	now := time.Now()
	from := startDay(now)
	dir := filepath.Join(home, ".omp/agent/sessions/work")
	path := filepath.Join(dir, "fork.jsonl")
	header := `{"type":"session","id":"fork","inheritedThroughEntryId":"private-marker"}` + "\n"
	row := fmt.Sprintf(`{"type":"message","id":"private-marker","timestamp":%q,"message":{"role":"assistant","provider":"anthropic","model":"claude","usage":{"input":13,"output":4}}}`+"\n", now.Format(time.RFC3339Nano))
	writeLog(t, path, header)
	first := scanPages(t, newScanner("omp", home, nil), from)
	if len(first) != 1 || len(first[0].Usage) != 0 {
		t.Fatal(first)
	}
	usage := fmt.Sprintf(`{"type":"model_usage","id":"usage","timestamp":%q,"provider":"openai","model":"gpt","usage":{"input":9,"cacheRead":3,"cost":{"total":0.5}}}`+"\n", now.Format(time.RFC3339Nano))
	writeLog(t, path, row+usage)
	writeLog(t, filepath.Join(dir, "fork/agent.jsonl"), row)
	writeLog(t, filepath.Join(dir, "unrelated/trace.jsonl"), usage)
	pages := scanPages(t, newScanner("omp", home, first[0].Cursors), from)
	if len(pages) != 2 || len(pages[0].Usage) != 1 || len(pages[1].Usage) != 1 {
		t.Fatal(pages)
	}
	var total int64
	for _, p := range pages {
		u := p.Usage[0]
		if u.Agent != "omp" || u.Model == "gpt" && *u.EstimatedUSDMicros != 500000 {
			t.Fatal(u)
		}
		total += *u.InputTokens + *u.OutputTokens
	}
	if total != 29 {
		t.Fatal(total)
	}
}
