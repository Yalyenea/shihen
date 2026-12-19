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
	"google.golang.org/protobuf/encoding/protowire"
)

func TestQoderUsage(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, ".qoder/projects/private-marker/session.jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	line := func(input, output, read int64) string {
		return fmt.Sprintf(`{"type":"assistant","timestamp":%q,"sessionId":"private-marker","uuid":"private-marker","message":{"model":"gpt-5","content":"private-marker","usage":{"request_id":"private-marker","input_tokens":%d,"output_tokens":%d,"cache_read_input_tokens":%d,"credits":9}}}`, now.Format(time.RFC3339Nano), input, output, read) + "\n"
	}
	if err := os.WriteFile(path, []byte(line(120, 12, 100)+line(120, 12, 100)+line(0, 0, 0)+line(1, 3, 4)), 0600); err != nil {
		t.Fatal(err)
	}
	from := startDay(now)
	pages := scanPages(t, newScanner("qoder", home, nil), from)
	if len(pages) != 1 || len(pages[0].Usage) != 1 {
		t.Fatal(pages)
	}
	u := pages[0].Usage[0]
	if u.Agent != "qoder" || u.Source != "ai:qoder" || u.AtMS != now.UnixMilli() || *u.InputTokens != 120 || *u.CachedTokens != 100 || *u.OutputTokens != 12 {
		t.Fatal(u)
	}
	if got := scanPages(t, newScanner("qoder", home, pages[0].Cursors), from); len(got) > 0 {
		t.Fatal("reimport", got)
	}
}

func TestAgyUsage(t *testing.T) {
	ctx := t.Context()
	home := t.TempDir()
	path := filepath.Join(home, "private-marker.db")
	db, err := sqlite.Open(ctx, path, sqlite.OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	number := func(n protowire.Number, v uint64) []byte {
		return protowire.AppendVarint(protowire.AppendTag(nil, n, protowire.VarintType), v)
	}
	field := func(n protowire.Number, b []byte) []byte {
		return protowire.AppendBytes(protowire.AppendTag(nil, n, protowire.BytesType), b)
	}
	now := time.Now().Truncate(time.Second)
	step := field(1, number(1, uint64(now.Unix())))
	counters := append(number(2, 35), number(3, 17)...)
	counters = append(counters, number(5, 15)...)
	counters = append(counters, field(7, []byte("private-marker"))...)
	counters = append(counters, number(9, 6)...)
	kv := append(field(1, []byte("last_step_index")), field(2, []byte("42"))...)
	gen := append(field(1, []byte("private-marker")), field(4, counters)...)
	gen = append(gen, field(19, []byte("gemini-2.5-pro"))...)
	gen = append(gen, field(20, kv)...)
	data := field(1, gen)
	for _, q := range []string{"CREATE TABLE steps(idx INTEGER PRIMARY KEY,metadata BLOB)", "CREATE TABLE gen_metadata(idx INTEGER PRIMARY KEY,data BLOB)"} {
		if _, err := db.Execute(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Execute(ctx, "INSERT INTO steps VALUES(42,?)", step); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Execute(ctx, "INSERT INTO gen_metadata VALUES(0,?),(1,?)", []byte{0xff}, data); err != nil {
		t.Fatal(err)
	}
	s := newScanner("agy", home, nil)
	from := now.Add(-time.Hour)
	page, err := s.scanAgy(ctx, path, from)
	if err != nil || len(page.Usage) != 1 || len(page.Cursors) != 1 {
		t.Fatal(err, page)
	}
	u := page.Usage[0]
	if u.AtMS != now.UnixMilli() || u.Model != "gemini-2.5-pro" || u.Agent != "agy" || *u.InputTokens != 50 || *u.CachedTokens != 15 || *u.OutputTokens != 17 {
		t.Fatal(u)
	}
	if b, _ := json.Marshal(page); strings.Contains(string(b), "private-marker") {
		t.Fatal("raw data retained")
	}
	s = newScanner("agy", home, page.Cursors)
	resumed, err := s.scanAgy(ctx, path, from)
	if err != nil || len(resumed.Usage) > 0 {
		t.Fatal(err, resumed)
	}
	if _, err := db.Execute(ctx, "INSERT INTO gen_metadata VALUES(2,?)", data); err != nil {
		t.Fatal(err)
	}
	more, err := s.scanAgy(ctx, path, from)
	if err != nil || len(more.Usage) != 1 || more.Usage[0].EventID != u.EventID {
		t.Fatal("response identity", more, err)
	}
}

func TestPiAndQoderCNUsage(t *testing.T) {
	home := t.TempDir()
	now := time.Now()
	from := startDay(now)
	stamp := now.Format(time.RFC3339Nano)
	path := filepath.Join(home, ".pi/agent/sessions/project/chat.jsonl")
	line := fmt.Sprintf(`{"type":"message","id":"private-marker","timestamp":%q,"message":{"role":"assistant","provider":"openai","model":"gpt-6.3-astra","responseId":"private-marker","usage":{"input":3,"cacheRead":22923,"cacheWrite":173,"output":128,"reasoning":50}}}`+"\n", stamp)
	writeLog(t, path, line+line)
	pages := scanPages(t, newScanner("pi", home, nil), from)
	if len(pages) != 1 || len(pages[0].Usage) != 1 {
		t.Fatal("Pi request not deduplicated")
	}
	u := pages[0].Usage[0]
	if *u.InputTokens != 23099 || *u.CachedTokens != 22923 || *u.CacheWriteTokens != 173 || *u.OutputTokens != 128 || *u.ReasoningTokens != 50 || *u.CostUSDMicros != 16043 {
		t.Fatal(u)
	}

	path = filepath.Join(home, ".qoder-cn/projects/project/chat/subagents/child.jsonl")
	line = fmt.Sprintf(`{"type":"assistant","timestamp":%q,"message":{"model":"abc","usage":{"request_id":"private-marker","input_tokens":0,"output_tokens":0,"credits":3.75}}}`+"\n", stamp)
	writeLog(t, path, line+line+fmt.Sprintf(`{"type":"assistant","timestamp":%q,"uuid":"private-marker","isApiErrorMessage":true}`+"\n", stamp))
	pages = scanPages(t, newScanner("qoder-cn", home, nil), from)
	if len(pages) != 1 || len(pages[0].Usage) != 1 {
		t.Fatal("Qoder CN requests")
	}
	u = pages[0].Usage[0]
	if *u.Credits != 3.75 || u.InputTokens != nil || u.CostUSDMicros != nil {
		t.Fatal(pages)
	}
}

func TestQuotaProjection(t *testing.T) {
	c := checkpoint{Salt: "salt"}
	now := time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC)
	agy := c.agyQuotas([]byte(`{"status":"SUCCESS","command":{"name":"usage","data":{"groups":[{"buckets":[{"id":"gemini-weekly","remaining_fraction":0.625794,"reset_time":"2026-12-23T01:35:09Z"},{"id":"gemini-5h","remaining_fraction":0},{"id":"3p-weekly","remaining_fraction":2}]}]}}}`), "private-marker", now)
	if len(agy) != 2 || *agy[0].Remaining != 62.58 || agy[0].ResetMS == nil || *agy[1].Remaining != 0 || agy[1].ResetMS != nil {
		t.Fatal(agy)
	}
	claude := c.claudeQuotas([]byte(`[{"type":"assistant","usage_report":{"rate_limits":{"limits":[{"kind":"weekly_all","percent":23,"resets_at":"2026-12-26T00:00:00Z"},{"kind":"session","percent":100},{"kind":"session"}]}}}]`), "private-marker", now)
	if len(claude) != 2 || *claude[0].Remaining != 77 || claude[0].ResetMS == nil || *claude[1].Remaining != 0 || claude[0].Account == "private-marker" {
		t.Fatal(claude)
	}
}

func TestQoderQuotaControlOnly(t *testing.T) {
	var sent strings.Builder
	replies := strings.NewReader(`{"type":"control_response","response":{"request_id":"init","subtype":"success"}}
{"type":"control_response","response":{"request_id":"quota","subtype":"success","response":{"usage":{"userId":"private-marker","expiresAt":1799596800000,"userQuota":{"total":3000,"remaining":1362}}}}}`)
	c := checkpoint{Salt: "salt"}
	qs := c.qoderFrames(&sent, replies, "qoder-cn")
	if len(qs) != 1 || *qs[0].Remaining != 45.4 || *qs[0].CreditsLeft != 1362 || qs[0].Account == "private-marker" {
		t.Fatal(qs)
	}
	lines := strings.Split(strings.TrimSpace(sent.String()), "\n")
	if len(lines) != 2 {
		t.Fatal(sent.String())
	}
	for i, method := range []string{"daemon.initialize", "daemon.get_usage_info"} {
		var f struct {
			Type    string
			Request struct{ Subtype string }
		}
		if json.Unmarshal([]byte(lines[i]), &f) != nil || f.Type != "control_request" || f.Request.Subtype != method {
			t.Fatal(lines[i])
		}
	}
}
