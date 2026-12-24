package collector

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

func TestKimiCodeAgentWires(t *testing.T) {
	home := t.TempDir()
	now := time.Now()
	from := startDay(now)
	wires := filepath.Join(home, ".kimi-code/sessions/private-marker/chat/agents")
	line := fmt.Sprintf(`{"type":"usage.record","model":"kimi-code/kimi-for-coding","usageScope":"turn","time":%d,"usage":{"inputOther":23,"inputCacheRead":19,"inputCacheCreation":6,"output":2}}`+"\n", now.UnixMilli())
	step := fmt.Sprintf(`{"type":"step.end","time":%d,"usage":{"inputOther":23}}`+"\n", now.UnixMilli())
	writeLog(t, filepath.Join(wires, "main/wire.jsonl"), step+line+line)
	writeLog(t, filepath.Join(wires, "main/extra.jsonl"), line)
	writeLog(t, filepath.Join(wires, "sub/wire.jsonl"), line)
	writeLog(t, filepath.Join(home, ".kimi/sessions/group/chat/wire.jsonl"), line)
	s := newScanner("kimi", home, nil)
	pages := scanPages(t, s, from)
	if len(pages) != 2 || len(pages[0].Usage) != 2 || len(pages[1].Usage) != 1 {
		t.Fatal(pages)
	}
	a, b, c := pages[0].Usage[0], pages[0].Usage[1], pages[1].Usage[0]
	if a.Agent != "kimi" || a.Provider != "kimi-code" || a.Model != "kimi-for-coding" || *a.InputTokens != 48 || *a.CacheWriteTokens != 6 || *a.CachedTokens != 19 || *a.OutputTokens != 2 {
		t.Fatal(a)
	}
	if *a.SessionHash != *c.SessionHash || a.EventID == b.EventID || a.EventID == c.EventID {
		t.Fatal("mixed wires")
	}
	cursors := append(pages[0].Cursors, pages[1].Cursors...)
	if got := scanPages(t, newScanner("kimi", home, cursors), from); len(got) != 0 {
		t.Fatal("duplicate records", got)
	}
}
