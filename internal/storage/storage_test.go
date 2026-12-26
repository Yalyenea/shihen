package storage

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	_ "time/tzdata"

	"github.com/egoist/mygo/plugins/sqlite"
	"shihen/internal/domain"
)

func openTest(t *testing.T, path string) *store {
	t.Helper()
	db, err := Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	return db.(*store)
}

func TestFileMigration(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "usage.db")
	db := openTest(t, path)
	for q, want := range map[string]any{"PRAGMA user_version": int64(len(migrations)), "PRAGMA auto_vacuum": int64(2), "PRAGMA journal_mode": "wal", "PRAGMA foreign_keys": int64(1)} {
		rows, err := db.db.Query(ctx, q)
		if err != nil || rows.Values[0][0] != want {
			t.Fatalf("%s: %v, %v", q, rows, err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db = openTest(t, path)
	if _, err := db.db.Execute(ctx, fmt.Sprintf("PRAGMA user_version=%d", len(migrations)+1)); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(ctx, path); err == nil {
		t.Fatal("accepted a newer database")
	}
}

func TestHistory(t *testing.T) {
	s := openTest(t, ":memory:")
	ctx := t.Context()
	loc := time.FixedZone("local", 5*3600+45*60)
	midnight := time.Date(2026, 1, 2, 0, 0, 0, 0, loc).UnixMilli()
	const minute = int64(60000)
	first := domain.Session{SessionID: "a", StartMS: midnight - 20*minute, EndMS: midnight - minute, Kind: "active", AppID: new("A"), AppName: new("Editor"), Switched: true}
	last := first
	last.EndMS = midnight + 5*minute
	key := domain.KeyMinute{MinuteMS: midnight - minute, ObservedMS: 1000, Counts: domain.KeyCounts{Alpha: 1, Digit: 1, Modifier: 1, Enter: 1, Backspace: 1, Arrow: 1, Space: 1, Other: 1, Shortcut: 2}, Chords: [6]int64{1, 0, 0, 0, 0, 1}, KeyCodes: map[int]int64{0: 3, 49: 5}, Combos: map[string]int64{"⌘C": 2, "⌘⇧P": 1}}
	latest := domain.SystemPoint{AtMS: midnight + 2000, CPUPct: new(2.5), GPUPct: new(12.5), GPUMemUsed: new(int64(512 << 20)), MemUsed: new(int64(0)), Charging: new(false), OnAC: new(true)}
	appRes := domain.AppResourceMinute{
		MinuteMS: midnight, AppID: "app:Chrome", Name: "Chrome",
		Samples: 2, ObservedMS: 4000, CPUMS: 1000, GPUMS: 400,
		MemBytesSum: 600 << 20, MemBytesMax: 350 << 20,
		DiskReadBytes: 1024, DiskWriteBytes: 2048, NetRxBytes: 4096, NetTxBytes: 512,
	}
	b := domain.Batch{
		Sessions:     []domain.Session{first, last, first, {SessionID: "idle", StartMS: last.EndMS, EndMS: midnight + 10*minute, Kind: "idle"}},
		Keys:         []domain.KeyMinute{key, key, {MinuteMS: midnight, ObservedMS: 2000}, {MinuteMS: midnight + minute, ObservedMS: 3000, Counts: domain.KeyCounts{Alpha: 1}}},
		System:       []domain.SystemPoint{latest, {AtMS: midnight + 1000}, {AtMS: midnight - 100}},
		AppResources: []domain.AppResourceMinute{appRes, appRes},
	}
	if err := s.Write(ctx, b); err != nil {
		t.Fatal(err)
	}
	w := domain.Window{Location: loc, FromMS: midnight - 30*minute, ToMS: midnight + 8*minute}
	h, err := s.Read(ctx, w)
	if err != nil {
		t.Fatal(err)
	}
	want := domain.Activity{ActiveMS: 25 * minute, IdleMS: 3 * minute, Sessions: 1, Switches: 1, FocusMS: 25 * minute, FocusCount: 1}
	quick, err := s.ReadTray(ctx, w, domain.TrayQuery{Activity: true})
	if err != nil || quick.ActiveMS != want.ActiveMS || len(quick.Hours)+len(quick.Apps)+len(quick.SysApps) != 0 {
		t.Fatalf("quick view activity: %v %+v", err, quick)
	}
	if h.Activity != want || len(h.Apps) != 1 || h.Apps[0].FocusCount != 1 || h.Apps[0].FocusMS != 25*minute {
		t.Fatalf("sessions: %+v, %+v", h.Activity, h.Apps)
	}
	for _, bs := range [][]domain.Bucket{h.Days, h.Hours} {
		if len(bs) != 2 || bs[0].EndMS != midnight || bs[0].FocusMS != 20*minute || bs[0].FocusCount != 1 || bs[1].FocusMS != 5*minute || bs[1].Sessions != 0 || bs[1].Switches != 0 {
			t.Fatalf("buckets: %+v", bs)
		}
		p := bs[1].System
		if p == nil || p.AtMS != latest.AtMS || *p.CPUPct != 2.5 || *p.GPUPct != 12.5 || *p.GPUMemUsed != 512<<20 || *p.Charging || !*p.OnAC || *p.MemUsed != 0 || p.Load1 != nil {
			t.Fatalf("system: %+v", p)
		}
	}
	if len(h.SysApps) != 1 || h.SysApps[0].AppID != "app:Chrome" || h.SysApps[0].CPUMS != 2000 || h.SysApps[0].CPUPct != 25 || h.SysApps[0].GPUPct != 10 || h.SysApps[0].MemBytes != 300<<20 || h.SysApps[0].MemPeakBytes != 350<<20 || h.SysApps[0].NetRxBytes != 8192 {
		t.Fatalf("sys apps: %+v", h.SysApps)
	}
	k := h.Keys
	if k.Total != 21 || k.ActiveMinutes != 2 || k.ObservedMS != 7000 || *k.KPM != 10.5 || k.Chords[0] != 2 || k.Chords[5] != 2 || h.Hours[0].Keys.Total != 20 || k.KeyCodes[0] != 6 || k.KeyCodes[49] != 10 || len(k.Combos) != 2 || k.Combos[0].Combo != "⌘C" || k.Combos[0].Hits != 4 {
		t.Fatalf("keys: %+v", k)
	}
	w.FromMS = midnight
	w.ToMS = midnight + minute
	h, err = s.Read(ctx, w)
	if err != nil || h.FocusMS != minute || h.FocusCount != 0 || h.Keys.KPM != nil || h.Keys.ObservedMS != 2000 {
		t.Fatalf("clipped: %+v %v", h, err)
	}
}

func TestRepeatedHour(t *testing.T) {
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	s := openTest(t, ":memory:")
	start := time.Date(2026, 11, 1, 0, 0, 0, 0, loc)
	w := domain.Window{Location: loc, FromMS: start.UnixMilli(), ToMS: start.AddDate(0, 0, 1).UnixMilli()}
	b := domain.Batch{Keys: []domain.KeyMinute{
		{MinuteMS: start.Add(time.Hour).UnixMilli(), ObservedMS: 10},
		{MinuteMS: start.Add(2 * time.Hour).UnixMilli(), ObservedMS: 20},
	}}
	if err := s.Write(t.Context(), b); err != nil {
		t.Fatal(err)
	}
	h, err := s.Read(t.Context(), w)
	if err != nil || len(h.Hours) != 25 || len(h.Days) != 1 || h.Hours[1].Keys.ObservedMS != 10 || h.Hours[2].Keys.ObservedMS != 20 {
		t.Fatalf("hours=%d days=%d err=%v", len(h.Hours), len(h.Days), err)
	}
}

func TestAIAtomicityAndPrune(t *testing.T) {
	s := openTest(t, ":memory:")
	ctx := t.Context()
	w := domain.Window{Location: time.UTC, FromMS: 0, ToMS: 60000}
	u := domain.Usage{AIGroup: domain.AIGroup{Source: "agent", Provider: "p"}, EventID: "1", AtMS: 1, SessionHash: new("s"), InputTokens: new(int64(42)), OutputTokens: new(int64(6))}
	u2 := u
	u2.EventID = "2"
	u2.OutputTokens = nil
	q := domain.Quota{Source: "agent", Scope: "weekly", AtMS: 5, Remaining: new(25.0), Capacity: new(100.0)}
	c := domain.Cursor{Source: "agent", StreamHash: "s", UpdatedMS: 5, Position: 9}
	page := domain.AIPage{Usage: []domain.Usage{u, u2}, Quotas: []domain.Quota{q}, Cursors: []domain.Cursor{c}}
	if err := s.Write(ctx, domain.Batch{AI: page}); err != nil {
		t.Fatal(err)
	}
	page.Quotas[0].AtMS = 4
	key := domain.KeyMinute{ObservedMS: 1, Counts: domain.KeyCounts{Shortcut: 1}, Chords: [6]int64{1}}
	b := domain.Batch{AI: page, Keys: []domain.KeyMinute{key}, System: []domain.SystemPoint{{AtMS: 1}}, AppResources: []domain.AppResourceMinute{{MinuteMS: 0, AppID: "a", Name: "A", Samples: 1}}, Sessions: []domain.Session{{SessionID: "i", Kind: "idle", EndMS: 5}}}
	if err := s.Write(ctx, b); err != nil {
		t.Fatal(err)
	}
	page.Cursors[0].Position = -1
	if err := s.Write(ctx, b); err == nil {
		t.Fatal("negative cursor accepted")
	}
	cs, err := s.LoadCursors(ctx, "agent")
	if err != nil || len(cs) != 1 || cs[0] != c {
		t.Fatalf("cursor: %v %v", cs, err)
	}
	h, err := s.Read(ctx, w)
	if err != nil {
		t.Fatal(err)
	}
	if len(h.AI) != 1 || *h.AI[0].Sessions != 1 || *h.AI[0].InputTokens != 84 || *h.AI[0].OutputTokens != 6 || h.AI[0].Requests != nil || h.Hours[0].AI.InputTokens != 84 || h.Days[0].AI.OutputTokens != 6 {
		t.Fatalf("usage: %+v hours=%+v", h.AI, h.Hours[0].AI)
	}
	if len(h.Quotas) != 1 || h.Quotas[0].AtMS != 5 || *h.Quotas[0].UsedPct != 75 || h.Keys.Total != 1 || h.Keys.Chords[0] != 1 {
		t.Fatalf("rollback: %+v", h)
	}
	if err := s.Prune(ctx, 60000); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"app_usage", "key_stats", "key_shortcut", "key_code_stats", "key_combo_stats", "sys_metrics", "app_sys_metrics", "ai_usage", "ai_cursor", "ai_quota"} {
		rows, err := s.db.Query(ctx, "SELECT count(*) FROM "+table)
		if err != nil || rows.Values[0][0] != int64(0) {
			t.Fatalf("%s not pruned: %v %v", table, rows, err)
		}
	}
}

func TestThirtyDaysAndTopApps(t *testing.T) {
	s := openTest(t, ":memory:")
	w := domain.Window{Location: time.UTC, Range: domain.Days30, ToMS: (30 * 24 * time.Hour).Milliseconds()}
	b := domain.Batch{Keys: []domain.KeyMinute{{MinuteMS: w.ToMS - 60000, ObservedMS: 1000, Counts: domain.KeyCounts{Space: 3}}, {MinuteMS: w.ToMS, ObservedMS: 10}}}
	for i := range 11 {
		id := string(rune('A' + i))
		start := int64(i) * 60000
		b.Sessions = append(b.Sessions, domain.Session{SessionID: id, AppID: &id, AppName: &id, Kind: "active", StartMS: start, EndMS: start + int64(i+1)*1000})
	}
	if err := s.Write(t.Context(), b); err != nil {
		t.Fatal(err)
	}
	h, err := s.Read(t.Context(), w)
	if err != nil {
		t.Fatal(err)
	}
	if len(h.Apps) != 11 || h.Apps[0].AppID != "K" || h.Apps[10].AppID != "A" || h.Sessions != 11 {
		t.Fatalf("ranking: %+v", h.Apps)
	}
	if len(h.Hours) != 720 || len(h.Days) != 30 || h.Keys.ObservedMS != 1000 || h.Days[29].Keys.Total != 3 || h.Hours[719].Keys.Total != 3 {
		t.Fatalf("unexpected range: %d hours, %d days, %+v", len(h.Hours), len(h.Days), h.Keys)
	}
}

func TestStatsClearExportAndAggregates(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "shihen.db")
	s := openTest(t, dbPath)

	base := time.Date(2026, 2, 1, 10, 0, 0, 0, time.UTC).UnixMilli()
	const minute = int64(60000)
	const hour = int64(3600000)

	b := domain.Batch{
		Sessions: []domain.Session{
			{SessionID: "s1", StartMS: base, EndMS: base + 10*minute, Kind: "active", AppID: new("com.test.app"), AppName: new("TestApp")},
		},
		Keys: []domain.KeyMinute{
			{MinuteMS: base, ObservedMS: 5000, Counts: domain.KeyCounts{Alpha: 10, Shortcut: 2}, Chords: [6]int64{1}, KeyCodes: map[int]int64{0: 10}, Combos: map[string]int64{"⌘C": 2}},
		},
		System: []domain.SystemPoint{
			{AtMS: base + 1000, CPUPct: new(20.0), MemUsed: new(int64(1000)), Charging: new(false)},
			{AtMS: base + minute + 1000, CPUPct: new(40.0), MemUsed: new(int64(3000)), Charging: new(true), Thermal: new("fair")},
			{AtMS: base + hour + 1000, CPUPct: new(60.0), MemUsed: new(int64(4000)), Thermal: new("nominal")},
		},
		AppResources: []domain.AppResourceMinute{
			{MinuteMS: base, AppID: "app:TestApp", Name: "TestApp", Samples: 1, ObservedMS: 2000, CPUMS: 200, MemBytesSum: 100, MemBytesMax: 100},
		},
		AI: domain.AIPage{
			Usage: []domain.Usage{
				{AIGroup: domain.AIGroup{Source: "ai:codex", Provider: "openai", Account: "local", Agent: "codex", Model: "gpt-5"}, EventID: "e1", AtMS: base + 5000, InputTokens: new(int64(100)), OutputTokens: new(int64(20)), Requests: new(int64(1))},
				{AIGroup: domain.AIGroup{Source: "ai:claude", Provider: "anthropic", Account: "local", Agent: "claude", Model: "claude-sonnet-4"}, EventID: "e2", AtMS: base + hour + 5000, InputTokens: new(int64(200)), OutputTokens: new(int64(50)), Requests: new(int64(1))},
			},
			Cursors: []domain.Cursor{{Source: "ai:codex", StreamHash: "h1", Generation: "{}", Position: 10, UpdatedMS: base}},
		},
	}
	if err := s.Write(ctx, b); err != nil {
		t.Fatal(err)
	}

	// Verify hourly & daily averages and AIByAgent breakdown.
	w := domain.Window{Location: time.UTC, FromMS: base, ToMS: base + 2*hour}
	h, err := s.Read(ctx, w)
	if err != nil {
		t.Fatal(err)
	}
	if len(h.Hours) != 2 || len(h.Days) != 1 {
		t.Fatalf("unexpected buckets: hours=%d days=%d", len(h.Hours), len(h.Days))
	}
	// Hour 0 averages (20, 40) -> 30 CPU, (1000, 3000) -> 2000 Mem; latest charging=true, thermal=fair.
	if h.Hours[0].System == nil || *h.Hours[0].System.CPUPct != 30 || *h.Hours[0].System.MemUsed != 2000 || !*h.Hours[0].System.Charging || *h.Hours[0].System.Thermal != "fair" {
		t.Fatalf("hour0 system: %+v", h.Hours[0].System)
	}
	// Both hours contribute all their samples, including the shorter hour.
	if h.Days[0].System == nil || *h.Days[0].System.CPUPct != 40 || *h.Days[0].System.MemUsed != 2667 || *h.Days[0].System.Thermal != "nominal" {
		t.Fatalf("day0 system: %+v", h.Days[0].System)
	}
	if h.Hours[0].AIByAgent["codex"].InputTokens != 100 || h.Hours[1].AIByAgent["claude"].InputTokens != 200 ||
		h.Days[0].AIByAgent["codex"].InputTokens != 100 || h.Days[0].AIByAgent["claude"].OutputTokens != 50 {
		t.Fatalf("AIByAgent mismatch: h0=%+v h1=%+v d0=%+v", h.Hours[0].AIByAgent, h.Hours[1].AIByAgent, h.Days[0].AIByAgent)
	}

	// Verify Stats.
	st, err := s.Stats(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if st.Path != dbPath || st.SizeBytes <= 0 || st.AppRows != 1 || st.KeyRows != 1 || st.SystemRows != 3 || st.AppSysRows != 1 || st.AIRows != 2 || st.OldestMS != base || st.NewestMS != base+hour+5000 {
		t.Fatalf("stats: %+v", st)
	}

	// Verify Export JSON & CSV.
	jsonPath := filepath.Join(dir, "out.json")
	if err := s.Export(ctx, w, "json", jsonPath); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(jsonPath)
	if err != nil {
		t.Fatal(err)
	}
	var exported struct {
		ExportedAtMS int64          `json:"exported_at_ms"`
		History      domain.History `json:"history"`
	}
	if err := json.Unmarshal(raw, &exported); err != nil || exported.ExportedAtMS == 0 || len(exported.History.Apps) != 1 || len(exported.History.AI) != 2 {
		t.Fatalf("json export: err=%v data=%+v", err, exported)
	}

	csvPath := filepath.Join(dir, "out.csv")
	if err := s.Export(ctx, w, "csv", csvPath); err != nil {
		t.Fatal(err)
	}
	cf, err := os.Open(csvPath)
	if err != nil {
		t.Fatal(err)
	}
	recs, err := csv.NewReader(cf).ReadAll()
	_ = cf.Close()
	if err != nil || len(recs) < 5 || recs[0][0] != "section" {
		t.Fatalf("csv export: err=%v rows=%d", err, len(recs))
	}

	// Verify Clear scoped (keys cascades to child tables) & invalid scope rejection.
	if err := s.Clear(ctx, "invalid"); err == nil {
		t.Fatal("accepted invalid clear scope")
	}
	if err := s.Clear(ctx, "keys"); err != nil {
		t.Fatal(err)
	}
	for _, tbl := range []string{"key_stats", "key_shortcut", "key_code_stats", "key_combo_stats"} {
		rows, err := s.db.Query(ctx, "SELECT count(*) FROM "+tbl)
		if err != nil || rows.Values[0][0] != int64(0) {
			t.Fatalf("%s not cleared via FK cascade: %v %v", tbl, rows, err)
		}
	}
	// Verify Clear all wipes everything including ai_cursor.
	if err := s.Clear(ctx, "all"); err != nil {
		t.Fatal(err)
	}
	st, err = s.Stats(ctx)
	if err != nil || st.AppRows != 0 || st.SystemRows != 0 || st.AIRows != 0 {
		t.Fatalf("after clear all: %+v %v", st, err)
	}
	if cs, err := s.LoadCursors(ctx, "ai:codex"); err != nil || len(cs) != 0 {
		t.Fatalf("ai_cursor not cleared: %v %v", cs, err)
	}
}

func TestV3MigrationPreservesUsage(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "old.db")
	db, err := sqlite.Open(ctx, path, sqlite.OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for i, sql := range []string{schemaV1, schemaV2, schemaV3} {
		if err := execMigration(ctx, db, sql, i+1); err != nil {
			t.Fatal(err)
		}
	}
	id := strings.Repeat("ab", 32)
	if _, err := db.Execute(ctx, `INSERT INTO ai_usage(source,event_id,at_ms,agent,model,account,provider,input_tokens,session_hash) VALUES('ai:test',?,100,'test','m','a','p',123,'s')`, id); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Execute(ctx, `INSERT INTO app_sys_metrics VALUES(0,'editor','Editor',1,1000,500,0,100,100,0,0,0,0)`); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	s := openTest(t, path)
	win := domain.Window{FromMS: 0, ToMS: 60000, Location: time.UTC}
	h, err := s.Read(ctx, win)
	if err != nil || len(h.AI) != 1 || *h.AI[0].InputTokens != 123 || len(h.SysApps) != 1 || h.SysApps[0].MemBytes != 100 {
		t.Fatal(err, h)
	}
	b := domain.Batch{AppResources: []domain.AppResourceMinute{{AppID: "editor", Name: "Editor", Samples: 1, ObservedMS: 1000, Omitted: domain.CPU | domain.Memory, GPUMS: 350}}, AI: domain.AIPage{Usage: []domain.Usage{{AIGroup: h.AI[0].AIGroup, EventID: id, AtMS: 100, SessionHash: new("s"), InputTokens: new(int64(456))}}}}
	if err := s.Write(ctx, b); err != nil {
		t.Fatal(err)
	}
	h, err = s.Read(ctx, win)
	if err != nil || *h.AI[0].InputTokens != 456 || h.Hours[0].AI.Events != 1 || h.SysApps[0].MemBytes != 100 || h.SysApps[0].CPUPct != 50 || h.SysApps[0].GPUPct != 17.5 {
		t.Fatal(err, h)
	}
	if err := s.Prune(ctx, 60000); err != nil {
		t.Fatal(err)
	}
	rows, err := s.db.Query(ctx, "SELECT (SELECT count(*) FROM ai_series)+(SELECT count(*) FROM resource_apps)")
	if err != nil || rows.Values[0][0].(int64) != 0 {
		t.Fatal("orphaned metadata", rows, err)
	}
}

func TestAIWindowSamples(t *testing.T) {
	s := openTest(t, ":memory:")
	ctx := t.Context()
	now := time.Now().UnixMilli()
	start := now - 86400000
	sample := func(at, reset int64, left float64) domain.Quota {
		return domain.Quota{Source: "ai:codex", Scope: "weekly", AtMS: at, ResetMS: new(reset), Remaining: new(left), Unit: new("percent")}
	}
	reset := now + 86400000
	u := domain.Usage{AIGroup: domain.AIGroup{Agent: "codex", Model: "one"}, EventID: "1", AtMS: start, SessionHash: new("shared"), InputTokens: new(int64(1))}
	v := u
	v.Model, v.EventID = "two", "2"
	page := domain.AIPage{Usage: []domain.Usage{u, v}, Quotas: []domain.Quota{
		sample(now, reset, 20), sample(start-60000, reset+1000, 70), sample(now-1000, reset, 27),
	}}
	if err := s.Write(ctx, domain.Batch{AI: page}); err != nil {
		t.Fatal(err)
	}
	w := domain.Window{Location: time.Local, FromMS: start, ToMS: now}
	h, err := s.Read(ctx, w)
	if err != nil || h.AISessions["codex"] != 1 || len(h.Quotas) != 1 || *h.Quotas[0].Remaining != 27 || *h.Quotas[0].StartRemaining != 70 || *h.LiveQuotas[0].Remaining != 20 {
		t.Fatal(err, h.Quotas, h.LiveQuotas, h.AISessions)
	}
	page.Quotas = []domain.Quota{sample(start-60000, start+1000, 15)}
	if err := s.Write(ctx, domain.Batch{AI: page}); err != nil {
		t.Fatal(err)
	}
	h, err = s.Read(ctx, w)
	if err != nil || h.Quotas[0].StartRemaining != nil {
		t.Fatal("compared across reset", err)
	}
}
