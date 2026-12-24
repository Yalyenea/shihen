package storage

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/plugins/sqlite"
	"shihen/internal/domain"
)

func TestEstimatedUsage(t *testing.T) {
	ctx := t.Context()
	s := openTest(t, ":memory:")
	usage := func(model, id string, micros *int64) domain.Usage {
		return domain.Usage{AIGroup: domain.AIGroup{Source: "ai:pi", Agent: "pi", Model: model},
			EventID: id, AtMS: 1, InputTokens: new(int64(100)), EstimatedUSDMicros: micros}
	}
	b := domain.Batch{AI: domain.AIPage{Usage: []domain.Usage{
		usage("free", "a", new(int64(0))), usage("unknown", "b", nil),
		usage("metered", "c", new(int64(650))), usage("metered", "d", new(int64(520))),
	}}}
	for range 2 {
		if err := s.Write(ctx, b); err != nil {
			t.Fatal(err)
		}
	}
	h, err := s.Read(ctx, domain.Window{Location: time.UTC, ToMS: 60000})
	if err != nil || len(h.AI) != 3 {
		t.Fatal(err, h.AI)
	}
	var buf bytes.Buffer
	if err := writeCSV(csv.NewWriter(&buf), &h); err != nil {
		t.Fatal(err)
	}
	rows, err := csv.NewReader(&buf).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	col := slices.Index(rows[0], "estimated_usd_micros")
	if col < 0 {
		t.Fatal(rows[0])
	}
	got := map[string]string{}
	for _, row := range rows[1:] {
		if row[0] == "ai" {
			got[row[3]] = row[col]
		}
	}
	if len(got) != 3 || got["free"] != "0" || got["unknown"] != "" || got["metered"] != "1170" {
		t.Fatal(got)
	}
}

func TestTokenOnlyMigrationAndClear(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "history.db")
	db, err := sqlite.Open(ctx, path, sqlite.OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for i, schema := range []string{schemaV1, schemaV2, schemaV3, schemaV4, schemaV5} {
		if err := execMigration(ctx, db, schema, i+1); err != nil {
			t.Fatal(err)
		}
	}
	for _, sql := range []string{
		"INSERT INTO ai_series VALUES(1,'provider','local','demo','model','session')",
		"INSERT INTO ai_usage(source,event_id,at_ms,series,input_tokens,output_tokens,cost_usd_micros,cost_kind) VALUES('ai:demo','event',1,1,12,3,200,'estimated')",
		"INSERT INTO ai_usage(source,event_id,at_ms,series,credits) VALUES('ai:demo','credits',2,1,12.5)",
		"INSERT INTO ai_quota(source,provider,account,scope,at_ms,credits_left,credit_limit) VALUES('ai:demo','provider','local','Credits',3,40,100)",
		`INSERT INTO ai_cursor VALUES('ai:opencode','opencode:messages','{"salt":"persisted","last_created":1,"last_id":"m"}',1,1)`,
	} {
		if _, err := db.Execute(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	s := openTest(t, path)
	rows, err := s.db.Query(ctx, "SELECT name FROM pragma_table_info('ai_usage') WHERE name IN ('cost_kind','cost_usd_micros','credits')")
	if err != nil || len(rows.Values) > 0 {
		t.Fatal(err, rows)
	}
	cursors, err := s.LoadCursors(ctx, "ai:opencode")
	if err != nil || len(cursors) != 1 || cursors[0].Position != 0 || !strings.Contains(cursors[0].Generation, "persisted") {
		t.Fatal(err, cursors)
	}
	w := domain.Window{Location: time.UTC, ToMS: 3600_000}
	h, err := s.Read(ctx, w)
	if err != nil || len(h.AI) != 1 || h.Hours[0].AI.Events != 1 || *h.AI[0].InputTokens != 12 || *h.AI[0].OutputTokens != 3 || len(h.Quotas) != 1 || *h.Quotas[0].CreditsLeft != 40 {
		t.Fatal(err, h)
	}
	if n, err := s.CountBefore(ctx, 4); err != nil || n != 2 {
		t.Fatal(n, err)
	}
	if err := s.Clear(ctx, "all"); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s = openTest(t, path)
	fresh := time.Now().UnixMilli() + 1
	page := domain.AIPage{Usage: []domain.Usage{
		{AIGroup: h.AI[0].AIGroup, EventID: "replayed", AtMS: 1, InputTokens: new(int64(12))},
		{AIGroup: h.AI[0].AIGroup, EventID: "new", AtMS: fresh, InputTokens: new(int64(8))},
	}, Quotas: h.Quotas}
	if err := s.Write(ctx, domain.Batch{AI: page}); err != nil {
		t.Fatal(err)
	}
	st, err := s.Stats(ctx)
	if err != nil || st.AIRows != 1 || st.OldestMS != fresh {
		t.Fatal(st, err)
	}
	h, err = s.Read(ctx, w)
	if err != nil || len(h.AI)+len(h.Quotas)+len(h.LiveQuotas) != 0 {
		t.Fatal(err, h)
	}
}

func TestExportAllRows(t *testing.T) {
	s := openTest(t, ":memory:")
	ctx := t.Context()
	var b domain.Batch
	combos := map[string]int64{}
	for i := range 201 {
		id := fmt.Sprint(i)
		b.Sessions = append(b.Sessions, domain.Session{SessionID: id, AppID: &id, AppName: &id, Kind: "active", StartMS: int64(i), EndMS: int64(i + 1)})
		combos[id] = 1
	}
	b.Keys = []domain.KeyMinute{{ObservedMS: 2000, Combos: combos, Counts: domain.KeyCounts{Shortcut: 201}}}
	if err := s.Write(ctx, b); err != nil {
		t.Fatal(err)
	}
	w := domain.Window{Location: time.UTC, ToMS: 7200_000}
	dir := t.TempDir()
	for _, format := range []string{"json", "csv"} {
		path := filepath.Join(dir, "export."+format)
		if err := s.Export(ctx, w, format, path); err != nil {
			t.Fatal(err)
		}
		file, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		defer file.Close()
		if format == "json" {
			var data struct{ History domain.History }
			if err := json.NewDecoder(file).Decode(&data); err != nil || len(data.History.Apps) != 201 || len(data.History.Keys.Combos) != 201 || data.History.ActiveMS != 201 {
				t.Fatal(err, "incomplete JSON")
			}
		} else {
			records, err := csv.NewReader(file).ReadAll()
			if err != nil {
				t.Fatal(err)
			}
			count := map[string]int{}
			for _, r := range records {
				count[r[0]]++
			}
			if count["app"] != 201 || count["shortcut"] != 201 || strings.Contains(strings.Join(records[0], ","), "cost") {
				t.Fatal(count, records[0])
			}
		}
	}
	// A delayed sample in a cached hour must invalidate that hour.
	if err := s.Write(ctx, domain.Batch{System: []domain.SystemPoint{{AtMS: 5, CPUPct: new(78.0)}}}); err != nil {
		t.Fatal(err)
	}
	h, err := s.Read(ctx, w)
	if err != nil || h.System == nil || *h.System.PeakCPU != 78 || h.ActiveMS != 201 || h.Hours[0].ActiveMS != 201 {
		t.Fatal(err, "stale cached history")
	}
	if err := s.Clear(ctx, "system"); err != nil {
		t.Fatal(err)
	}
	h, err = s.Read(ctx, w)
	if err != nil || h.System != nil {
		t.Fatal(err, "cleared data in cache")
	}
}
