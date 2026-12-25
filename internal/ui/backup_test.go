package ui

import (
	"context"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"shihen/internal/domain"
)

type fakeBackupManager struct {
	restored chan string
}

func (m *fakeBackupManager) BackupDir() string                    { return "/backups" }
func (m *fakeBackupManager) Save(context.Context) (string, error) { return "/backups/saved.db", nil }
func (m *fakeBackupManager) PreviewRestore(_ context.Context, path, scope string) (domain.RestorePreview, error) {
	now := time.Now()
	return domain.RestorePreview{OldestMS: now.AddDate(0, 0, -5).UnixMilli(), NewestMS: now.UnixMilli(), Rows: 12, Conflicts: 5, Added: 7}, nil
}
func (m *fakeBackupManager) Restore(ctx context.Context, path, scope string) (domain.RestorePreview, error) {
	m.restored <- scope
	return m.PreviewRestore(ctx, path, scope)
}
func TestBackupPreviewConfirmation(t *testing.T) {
	d := newFakeDashboard()
	d.initial = sampleSnapshot(time.Now().UnixMilli())
	m := &fakeBackupManager{restored: make(chan string, 2)}
	host := HostActions{Backups: &BackupHost{Manager: m, Pick: func(folder bool) (string, error) { return "/backups/saved.db", nil }}}
	tt := ui.NewTester(RootWithHost(d, host), 1100, 1900)
	defer tt.Close()
	tt.SetLocale("zh-Hans")
	waitForText(t, tt, "Terminal")
	click := func(s string) {
		t.Helper()
		if err := tt.Click(s); err != nil {
			t.Fatal(s, err)
		}
	}
	click("设置")
	click("存储")
	click("备份与恢复")
	click("立即备份")
	waitForText(t, tt, "已保存 saved.db")
	click("恢复范围 · 应用")
	click("选择备份并预览")
	waitForText(t, tt, "预计补回 7 条")
	click("取消")
	if len(m.restored) != 0 {
		t.Fatal("restored without confirmation")
	}
	click("选择备份并预览")
	waitForText(t, tt, "跳过 5 条")
	click("合并记录")
	waitForText(t, tt, "已补回 7 条记录")
	if scope := <-m.restored; scope != "apps" {
		t.Fatal("wrong restore scope", scope)
	}
}

type backupFolderFixture struct {
	fakeBackupManager
	dir string
}

func (m *backupFolderFixture) BackupDir() string { return m.dir }

func TestBackupSettingsCompactActions(t *testing.T) {
	d := newFakeDashboard()
	d.initial = sampleSnapshot(time.Now().UnixMilli())
	m := &backupFolderFixture{dir: domain.DefaultBackupDir(d.stats.Path)}
	opened := make(chan string, 1)
	const custom = "/sync/A very long folder name that should never displace the backup button"
	host := HostActions{SidebarOpen: true, Backups: &BackupHost{
		Manager: m,
		Pick: func(folder bool) (string, error) {
			if folder {
				return custom, nil
			}
			return "/snap.db", nil
		},
		SetDir: func(path string) error {
			if path == "" {
				path = domain.DefaultBackupDir(d.stats.Path)
			}
			m.dir = path
			return nil
		},
		ShowFolder: func() error { opened <- m.BackupDir(); return nil },
	}}
	tt := ui.NewTester(RootWithHost(d, host), 560, 780)
	defer tt.Close()
	tt.SetLocale("en")
	waitForText(t, tt, "Terminal")
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(label, err)
		}
	}
	click("Settings")
	click("Storage")
	click("Backups and recovery")
	waitForText(t, tt, "Default folder")
	if tt.HasText("Use default") {
		t.Fatal("default action already visible")
	}
	click("Change folder")
	waitForText(t, tt, "Use default")
	if tt.HasText("/sync/") {
		t.Fatal("showing full directory in the form")
	}
	backup, ok := tt.Find("Back up now")
	preview, ok2 := tt.Find("Preview backup…")
	if !ok || !ok2 || backup.X != preview.X || backup.W != preview.W || backup.X+backup.W > 560 {
		t.Fatal(backup, preview)
	}
	click("Open folder")
	select {
	case got := <-opened:
		if got != custom {
			t.Fatal(got)
		}
	case <-time.After(time.Second):
		t.Fatal("folder did not open")
	}
	for deadline := time.Now().Add(time.Second); time.Now().Before(deadline); {
		tt.Frame()
		if err := tt.Click("Use default"); err == nil {
			break
		}
		time.Sleep(time.Millisecond)
	}
	waitForText(t, tt, "Default folder")
	click("Restore")
	click("Keyboard")
	tt.Resize(1100, 780)
	click("Preview backup…")
	waitForText(t, tt, "Keyboard ·")
	click("Cancel")
}
