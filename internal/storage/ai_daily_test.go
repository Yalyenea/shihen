package storage

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"shihen/internal/domain"
)

func TestClaudeFullHistory(t *testing.T) {
	s := openTest(t, ":memory:")
	ctx := t.Context()
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.Local)
	a := domain.DayStart(now, -200)
	b := domain.DayStart(now, -199)
	daily := domain.AIPage{Daily: []domain.AIDaily{{StartMS: a.UnixMilli(), EndMS: b.UnixMilli(), Model: "sonnet", Tokens: 42000}}}
	write := func(page domain.AIPage) {
		t.Helper()
		if err := s.Write(ctx, domain.Batch{AI: page}); err != nil {
			t.Fatal(err)
		}
	}
	write(daily)
	write(daily)
	check := func(detail, daily int64) {
		t.Helper()
		h, err := s.Read(ctx, domain.ResolveWindow(now, domain.AllTime, 0, 0))
		if err != nil {
			t.Fatal(err)
		}
		if h.Window.FromMS != a.UnixMilli() || len(h.Days) != 201 || len(h.AI) != 1 || h.AI[0].DailyTokens != daily || h.Days[0].AIByAgent["claude"].DailyTokens != daily || h.Days[0].AI.InputTokens != detail {
			t.Fatalf("unexpected aggregate %v %+v", h.Window, h.AI)
		}
		if u, err := s.ReadAITokens(ctx, h.Window); err != nil || u.Total != detail+daily || u.ByAgent["claude"] != u.Total {
			t.Fatal("quick usage", u, err)
		}
		days, err := s.ReadActivity(ctx, now)
		if err != nil || days[164].TokensByAgent["claude"] != detail+daily {
			t.Fatal("heatmap", err, days[164].AITokens)
		}
	}
	check(0, 42000)
	tray, err := s.ReadTray(ctx, domain.ResolveWindow(now, domain.AllTime, 0, 0), domain.TrayQuery{Quotas: true})
	if err != nil || len(tray.Days) != 0 || len(tray.AI) != 0 {
		t.Fatal("quota query loaded usage details", err, tray.AI)
	}
	// Shifted timezone boundaries for the same model replace the overlapping row instead of double-counting.
	shifted := domain.AIPage{Daily: []domain.AIDaily{{StartMS: a.Add(3 * time.Hour).UnixMilli(), EndMS: b.Add(3 * time.Hour).UnixMilli(), Model: "sonnet", Tokens: 42000}}}
	write(shifted)
	write(daily)
	check(0, 42000)
	h, err := s.Read(ctx, domain.Window{Location: now.Location(), FromMS: a.UnixMilli(), ToMS: b.UnixMilli() - 1})
	if err != nil || len(h.AI) > 0 {
		t.Fatal("partial date counted", err)
	}
	write(domain.AIPage{Usage: []domain.Usage{{AIGroup: domain.AIGroup{Source: "ai:claude", Agent: "claude", Provider: "anthropic", Account: "local", Model: "sonnet"}, EventID: "r", AtMS: a.UnixMilli() + 100, InputTokens: new(int64(567))}}})
	check(567, 0)
	if err := s.Clear(ctx, "ai"); err != nil {
		t.Fatal(err)
	}
	write(daily)
	h, err = s.Read(ctx, domain.ResolveWindow(now, domain.AllTime, 0, 0))
	if err != nil || len(h.AI) > 0 {
		t.Fatal("reimported cleared data", err)
	}
}

func TestAIDailyBackupAndOverlapRestore(t *testing.T) {
	ctx := t.Context()
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.Local)
	a := domain.DayStart(now, -5)
	b := domain.DayStart(now, -4)

	dir := t.TempDir()
	src := openTest(t, filepath.Join(dir, "src.db"))
	if err := src.Write(ctx, domain.Batch{AI: domain.AIPage{Daily: []domain.AIDaily{
		{StartMS: a.UnixMilli(), EndMS: b.UnixMilli(), Model: "sonnet", Tokens: 1000},
	}}}); err != nil {
		t.Fatal(err)
	}
	if err := src.ScheduledBackup(ctx, now); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(src.BackupDir())
	if err != nil || len(entries) == 0 {
		t.Fatalf("expected scheduled backup for ai_daily-only db, got %d (%v)", len(entries), err)
	}
	backupPath := filepath.Join(src.BackupDir(), entries[0].Name())

	dst := openTest(t, filepath.Join(dir, "dst.db"))
	if err := dst.Write(ctx, domain.Batch{AI: domain.AIPage{Daily: []domain.AIDaily{
		{StartMS: a.Add(2 * time.Hour).UnixMilli(), EndMS: b.Add(2 * time.Hour).UnixMilli(), Model: "sonnet", Tokens: 1000},
	}}}); err != nil {
		t.Fatal(err)
	}
	preview, err := dst.PreviewRestore(ctx, backupPath, "ai")
	if err != nil {
		t.Fatal(err)
	}
	if preview.NewestMS != b.UnixMilli()-1 {
		t.Fatalf("expected NewestMS=%d, got %d", b.UnixMilli()-1, preview.NewestMS)
	}
	if preview.Added != 0 || preview.Conflicts != 1 {
		t.Fatalf("expected overlapping ai_daily row skipped, got added=%d conflicts=%d", preview.Added, preview.Conflicts)
	}
}
