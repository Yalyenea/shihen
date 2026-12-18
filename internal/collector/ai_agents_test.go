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
