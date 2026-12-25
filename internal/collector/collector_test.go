package collector

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	"shihen/internal/domain"
)

func TestCollectors(t *testing.T) {
	got := New(domain.HistorySettings{}).Sources()
	want := []string{"app_usage", "key_stats", "sys_metrics", "ai:codex", "ai:claude", "ai:opencode", "ai:qoder", "ai:qoder-cn", "ai:pi", "ai:agy", "ai:devin",
		"ai:kimi", "ai:qwen", "ai:omp", "ai:hermes", "ai:copilot", "ai:cline", "ai:kilo", "ai:amp"}
	if len(got) != len(want) {
		t.Fatal("collector count")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	for i, c := range got {
		if c.ID() != want[i] {
			t.Fatal(c.ID())
		}
		if err := c.Run(ctx, nil, nil); err != nil {
			t.Fatal(err)
		}
	}
}

func TestKeyMinute(t *testing.T) {
	var w keyWindow
	w.advance(119700)
	for _, k := range []int64{8, 9, 7, 6, 1, 3} {
		countKey(&w.current, k, command)
	}
	countKey(&w.current, 8, command|shift)
	countKey(&w.current, 0, shift)
	for _, k := range []int64{19, 49, 36, 51, 125, 122} {
		countKey(&w.current, k, 0)
	}
	w.current.Counts.Modifier++
	w.advance(120000)
	countKey(&w.current, 0, option)
	var minutes []domain.KeyMinute
	err := w.flush(time.UnixMilli(120125), func(e domain.Event) error { minutes = append(minutes, *e.Keys); return nil })
	if err != nil || len(minutes) != 2 {
		t.Fatal("flush")
	}
	a, b := minutes[0], minutes[1]
	if a.MinuteMS != 60000 || a.ObservedMS != 300 || a.Counts.Total() != 15 || a.Counts.Shortcut != 7 || a.Chords != [6]int64{1, 1, 1, 1, 1, 1} || a.KeyCodes[8] != 2 || a.Combos["⌘C"] != 1 || a.Combos["⇧⌘C"] != 1 {
		t.Fatal(a)
	}
	if b.MinuteMS != 120000 || b.ObservedMS != 125 || b.Counts.Shortcut != 1 || b.Combos["⌥A"] != 1 {
		t.Fatal(b)
	}
	wantLabels := map[int64]string{
		122: "⌘F1", 120: "⌘F2", 99: "⌘F3", 118: "⌘F4", 96: "⌘F5", 97: "⌘F6",
		98: "⌘F7", 100: "⌘F8", 101: "⌘F9", 109: "⌘F10", 103: "⌘F11", 111: "⌘F12",
		115: "⌘Home", 119: "⌘End", 116: "⌘PgUp", 121: "⌘PgDn",
	}
	for code, want := range wantLabels {
		if got := formatCombo(code, command); got != want {
			t.Fatalf("formatCombo(%d, command) = %q, want %q", code, got, want)
		}
	}
}

func TestKeyFlushOnMinuteBoundary(t *testing.T) {
	var w keyWindow
	w.advance(119990)
	w.advance(120000)
	countKey(&w.current, 49, 0)
	var hits int64
	err := w.flush(time.UnixMilli(120000), func(e domain.Event) error {
		if e.Keys.ObservedMS <= 0 {
			t.Fatal("empty observation would invalidate the storage transaction")
		}
		hits += e.Keys.Counts.Total()
		return nil
	})
	if err != nil || hits != 1 {
		t.Fatal(hits, err)
	}
}

func TestRates(t *testing.T) {
	a := counters{"keep": {10, 20}, "removed": {10, 20}, "reset": {100, 200}}
	b := counters{"keep": {40, 60}, "new": {200, 100}, "reset": {1, 2}}
	x, y := rates(a, b, 2, 6)
	if *x != 15 || *y != 20 {
		t.Fatal("bad rates")
	}
	for _, v := range []float64{0, -1, 7} {
		if x, y := rates(a, b, v, 6); x != nil || y != nil {
			t.Fatal("bad interval")
		}
	}
	if x, y := rates(nil, b, 1, 6); x != nil || y != nil {
		t.Fatal("no baseline")
	}
	if pct := cpuPercent(&cpu.TimesStat{}, &cpu.TimesStat{User: 1, System: 1, Idle: 5, Iowait: 3, Guest: 1}); pct == nil || *pct != 20 {
		t.Fatal("cpu")
	}
}

func TestSystemFirstFrame(t *testing.T) {
	var b baseline
	p := b.sample(0)
	if p.CPUPct != nil || p.ReadBPS != nil || p.WriteBPS != nil || p.RxBPS != nil || p.TxBPS != nil {
		t.Fatal("first rates")
	}
	if p.MemTotal == nil || p.DiskTotal == nil || p.DiskUsed == nil || b.cpu == nil {
		t.Fatal("missing system counters")
	}
	checkDiskSpace(t, p)
	t.Logf("disk used=%d total=%d (%.2f%%)", *p.DiskUsed, *p.DiskTotal, 100*float64(*p.DiskUsed)/float64(*p.DiskTotal))
	t.Logf("network=%d disk=%d battery=%t ac=%t", len(b.net), len(b.disk), p.BatteryPct != nil, p.OnAC != nil)
}

func writeLog(t *testing.T, name, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0700); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(name, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err = f.WriteString(body); err != nil {
		t.Fatal(err)
	}
}

func scanPages(t *testing.T, s *scanner, from time.Time) []domain.AIPage {
	t.Helper()
	var pages []domain.AIPage
	for _, name := range s.discover(from) {
		err := s.scan(t.Context(), name, from, func(e domain.Event) error {
			pages = append(pages, *e.AI)
			b, err := json.Marshal(e)
			if err != nil || strings.Contains(string(b), "private-marker") {
				t.Fatal("unexpected raw field")
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return pages
}

func TestCodexResume(t *testing.T) {
	home := t.TempDir()
	now := time.Now()
	from := startDay(now).AddDate(0, 0, -34)
	path := filepath.Join(home, ".codex/sessions", now.Format("2006/01/02"), "rollout-private-marker.jsonl")
	line := func(n int) string {
		return fmt.Sprintf(`{"type":"event_msg","timestamp":%q,"payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":%d,"cached_input_tokens":%d,"output_tokens":%d}},"rate_limits":{"limit_id":"codex","primary":{"window_minutes":300,"used_percent":25},"secondary":{"window_minutes":10080,"used_percent":0,"resets_at":1800000000}}}}`, now.Format(time.RFC3339Nano), n, n/2, n/4) + "\n"
	}
	first := `{"type":"session_meta","payload":{"id":"private-marker"}}
{"type":"turn_context","payload":{"model":"gpt-5.2"}}
{"type":"response_item","payload":{"content":[{"text":"private-marker"}]}}
` + line(100) + line(100)
	writeLog(t, path, first+line(140)[:13])
	s := newScanner("codex", home, nil)
	pages := scanPages(t, s, from)
	if len(pages) != 1 || len(pages[0].Usage) != 1 || len(pages[0].Quotas) != 2 {
		t.Fatal("duplicate usage or quota")
	}
	p := pages[0]
	a := p.Usage[0]
	if a.Model != "gpt-5.2" || *a.InputTokens != 100 || *a.OutputTokens != 25 || *a.CachedTokens != 50 {
		t.Fatal("codex totals")
	}
	if p.Quotas[0].Scope != "codex:300m" || p.Quotas[1].Scope != "weekly" || *p.Quotas[1].Remaining != 100 || *p.Quotas[1].ResetMS != 1800000000000 {
		t.Fatal("quota")
	}
	if p.Cursors[0].Position != int64(len(first)) || len(p.Cursors[0].StreamHash) != 64 {
		t.Fatal("partial cursor")
	}
	s = newScanner("codex", home, p.Cursors)
	if len(scanPages(t, s, from)) != 0 {
		t.Fatal("partial tail replay")
	}
	writeLog(t, path, line(140)[13:])
	pages = scanPages(t, s, from)
	b := pages[0].Usage[0]
	if *b.SessionHash != *a.SessionHash || *b.InputTokens != 40 || *b.CachedTokens != 20 || *b.OutputTokens != 10 || b.Model != a.Model {
		t.Fatal("resume delta")
	}
	archive := filepath.Join(home, ".codex/archived_sessions", filepath.Base(path))
	if err := os.MkdirAll(filepath.Dir(archive), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(path, archive); err != nil {
		t.Fatal(err)
	}
	if len(scanPages(t, s, from)) != 0 {
		t.Fatal("archive replay")
	}
	writeLog(t, archive, line(4)+line(8))
	p = scanPages(t, s, from)[0]
	if len(p.Usage) != 1 || *p.Usage[0].InputTokens != 4 {
		t.Fatal("counter reset")
	}
}

func TestClaudePages(t *testing.T) {
	home := t.TempDir()
	from := startDay(time.Now()).AddDate(0, 0, -34)
	path := filepath.Join(home, ".claude/projects/private-marker/session.jsonl")
	line := func(at time.Time, i int) string {
		return fmt.Sprintf(`{"type":"assistant","timestamp":%q,"sessionId":"private-marker","requestId":"req%d","message":{"id":"private-marker","model":"claude-sonnet-4-5-20250929","content":[{"text":"private-marker"}],"usage":{"input_tokens":10,"cache_creation_input_tokens":4,"cache_read_input_tokens":10,"output_tokens":2}}}`, at.Format(time.RFC3339Nano), i) + "\n"
	}
	var data strings.Builder
	data.WriteString(line(from.Add(-time.Second), -1))
	data.WriteString(line(from, 0))
	for i := range 257 {
		data.WriteString(line(from, i))
	}
	writeLog(t, path, data.String())
	s := newScanner("claude", home, nil)
	pages := scanPages(t, s, from)
	if len(pages) != 2 || len(pages[0].Usage) != 256 || len(pages[1].Usage) != 1 {
		t.Fatal("pagination or dedup")
	}
	u := pages[0].Usage[0]
	if *u.InputTokens != 24 || *u.CachedTokens != 10 || *u.OutputTokens != 2 || *u.CacheWriteTokens != 4 {
		t.Fatal("claude accounting")
	}
	again := scanPages(t, newScanner("claude", home, pages[0].Cursors), from)
	if len(again) != 1 || len(again[0].Usage) != 1 || again[0].Usage[0].EventID != pages[1].Usage[0].EventID {
		t.Fatal("page checkpoint")
	}
	writeLog(t, path, line(from, 300))
	stop := errors.New("stop")
	err := s.scan(t.Context(), path, from, func(domain.Event) error { return stop })
	if err != stop || len(scanPages(t, s, from)) != 1 {
		t.Fatal("lost failed emission")
	}
}

func TestCodexMixedCounters(t *testing.T) {
	c := checkpoint{Model: "unknown"}
	read := func(info string) (*domain.Usage, []domain.Quota) {
		var page domain.AIPage
		u := c.codex([]byte(`{"timestamp":"2026-12-18T10:00:00Z","type":"event_msg","payload":{"type":"token_count","rate_limits":{"limit_id":"other","secondary":{"window_minutes":10080,"used_percent":23}},"info":`+info+`}}`), time.Time{}, 0, &page)
		return u, page.Quotas
	}
	u, _ := read(`{"total_token_usage":{"input_tokens":20}}`)
	if u == nil || *u.InputTokens != 20 {
		t.Fatal("missing cumulative usage")
	}
	u, _ = read(`{"last_token_usage":{"input_tokens":5}}`)
	if u == nil || *u.InputTokens != 5 {
		t.Fatal("missing last usage")
	}
	u, q := read("null")
	if u != nil || len(q) != 1 || q[0].Scope != "other:10080m" {
		t.Fatal("limit-only update")
	}
	u, _ = read(`{"total_token_usage":{"input_tokens":30}}`)
	if u == nil || *u.InputTokens != 5 {
		t.Fatal("double counted incremental usage")
	}
}

func testSymlink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		if runtime.GOOS == "windows" && errors.Is(err, syscall.Errno(1314)) {
			t.Skip("Windows account lacks symbolic link privilege")
		}
		t.Fatal(err)
	}
}

func TestIgnoreRedirectedLogs(t *testing.T) {
	home := t.TempDir()
	now := time.Now()
	s := newScanner("codex", home, nil)
	dir := filepath.Join(s.home, "sessions", now.Format("2006/01/02"))
	writeLog(t, filepath.Join(dir, "other.jsonl"), "{}\n")
	testSymlink(t, "other.jsonl", filepath.Join(dir, "rollout-link.jsonl"))
	testSymlink(t, dir, filepath.Join(s.home, "archived_sessions"))
	if len(s.discover(startDay(now).AddDate(0, 0, -34))) != 0 {
		t.Fatal("followed redirect")
	}
}

func TestClaudeSubagentDiscovery(t *testing.T) {
	home := t.TempDir()
	now := time.Now()
	from := startDay(now).AddDate(0, 0, -34)
	proj := filepath.Join(home, ".claude/projects/demo")
	makeLine := func(req string) string {
		return fmt.Sprintf(`{"type":"assistant","timestamp":%q,"sessionId":"private-marker","requestId":%q,"message":{"id":%q,"model":"claude-sonnet-4-5-20250929","usage":{"input_tokens":5,"output_tokens":3}}}`, now.Format(time.RFC3339Nano), req, req) + "\n"
	}

	top := filepath.Join(proj, "root.jsonl")
	sub1 := filepath.Join(proj, "sess-a", "subagents", "agent-1.jsonl")
	sub2 := filepath.Join(proj, "sess-b", "subagents", "agent-1.jsonl")
	writeLog(t, top, makeLine("r0"))
	writeLog(t, sub1, makeLine("r1"))
	writeLog(t, sub2, makeLine("r2"))

	// Symlinked session dir, symlinked subagents dir, and symlinked transcript must all be ignored.
	t.Run("redirects", func(t *testing.T) {
		outside := filepath.Join(t.TempDir(), "escape.jsonl")
		writeLog(t, outside, makeLine("bad"))
		testSymlink(t, filepath.Dir(outside), filepath.Join(proj, "sess-link"))
		if err := os.MkdirAll(filepath.Join(proj, "sess-c"), 0700); err != nil {
			t.Fatal(err)
		}
		testSymlink(t, filepath.Dir(outside), filepath.Join(proj, "sess-c", "subagents"))
		testSymlink(t, outside, filepath.Join(proj, "sess-a", "subagents", "linked.jsonl"))
		if len(newScanner("claude", home, nil).discover(from)) != 3 {
			t.Fatal("followed redirect")
		}
	})

	s := newScanner("claude", home, nil)
	got := s.discover(from)
	if len(got) != 3 {
		t.Fatalf("discovered %d files (%v), want 3", len(got), got)
	}
	pages := scanPages(t, s, from)
	if len(pages) != 3 {
		t.Fatalf("scanned %d pages, want 3", len(pages))
	}
	hashes := make(map[string]bool)
	for _, p := range pages {
		hashes[p.Cursors[0].StreamHash] = true
	}
	if len(hashes) != 3 {
		t.Fatalf("expected 3 distinct stream hashes for top + two subagents, got %d", len(hashes))
	}
}

func TestDisabledNetworkKeepsDisk(t *testing.T) {
	var b baseline
	b.sample(0)
	p := b.sample(domain.Network)
	if b.net != nil || p.RxBPS != nil || p.TxBPS != nil || p.DiskTotal == nil || p.MemTotal == nil {
		t.Fatal("network off affected other resources")
	}
	p = b.sample(0)
	if p.RxBPS != nil || p.TxBPS != nil {
		t.Fatal("new baseline must skip traffic during pause")
	}
}

func TestCodexNativeReplay(t *testing.T) {
	home := t.TempDir()
	now := time.Now()
	from := startDay(now)
	path := filepath.Join(home, ".codex/sessions", now.Format("2006/01/02"), "rollout-chat.jsonl")
	stamp := now.Format(time.RFC3339Nano)
	record := func(id string) string {
		return fmt.Sprintf(`{"type":"token_usage_record","timestamp":%q,"payload":{"model":"gpt-6.3-astra","session_id":"private-marker","response_id":%q,"usage":{"input_tokens":448961,"cached_input_tokens":448665,"output_tokens":3483,"reasoning_output_tokens":30}}}`+"\n", stamp, id)
	}
	counter := func(at time.Time) string {
		return fmt.Sprintf(`{"type":"event_msg","timestamp":%q,"payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":448961,"cached_input_tokens":448665,"output_tokens":3483}},"rate_limits":{"primary":{"used_percent":30,"window_minutes":10080}}}}`+"\n", at.Format(time.RFC3339Nano))
	}
	writeLog(t, path, record("private-marker")+counter(now)+record("compaction")+record("compaction"))
	s := newScanner("codex", home, nil)
	key := checkpoint{Salt: s.salt}
	stream := key.hash(s.source, filepath.Base(path))
	key.Session = key.hash("stream", stream)
	legacy := key.codex([]byte(counter(now)), from, 0, &domain.AIPage{})
	gen, _ := json.Marshal(key)
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	resume := []domain.Cursor{{Source: s.source, StreamHash: stream, Generation: string(gen), Position: info.Size()}}
	p := scanPages(t, newScanner("codex", home, resume), from)[0]
	if len(p.Usage) != 2 || len(p.Quotas) != 1 || len(p.ReplacedCodexIDs) != 1 || p.ReplacedCodexIDs[0] != legacy.EventID {
		t.Fatal(p)
	}
	u := p.Usage[0]
	if *u.ReasoningTokens != 30 || *u.OutputTokens != 3483 || *u.Requests != 1 {
		t.Fatal(u)
	}
	writeLog(t, path, counter(now.Add(time.Second))+counter(now.Add(2*time.Second)))
	p = scanPages(t, newScanner("codex", home, p.Cursors), from)[0]
	if len(p.Usage)+len(p.ReplacedCodexIDs) != 0 || len(p.Quotas) != 2 {
		t.Fatal("resumed counters must only emit quotas")
	}
}
