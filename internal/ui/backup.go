package ui

import (
	"context"
	"fmt"
	"path/filepath"
	"time"

	"shihen/internal/domain"
	"shihen/internal/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type BackupHost struct {
	Manager interface {
		BackupDir() string
		Save(context.Context) (string, error)
		PreviewRestore(context.Context, string, string) (domain.RestorePreview, error)
		Restore(context.Context, string, string) (domain.RestorePreview, error)
	}
	Pick       func(folder bool) (string, error)
	SetDir     func(string) error
	ShowFolder func() error
}

func backupSettings(st *appState, choices []choice[string]) {
	host := st.host.Backups
	dir := ui.NewSignal(host.Manager.BackupDir())
	notice := ui.NewSignal("")
	failed := ui.NewSignal(false)
	working := ui.NewSignal(false)
	scope := ui.NewSignal("all")
	confirm := ui.NewSignal(false)
	message := ui.NewSignal("")
	var path, selected string
	alive := true
	ui.OnCleanup(func() { alive = false })

	run := func(progress string, work func(context.Context) error, done func()) {
		if !st.storageBusy.CompareAndSwap(false, true) {
			return
		}
		working.Set(true)
		failed.Set(false)
		notice.Set(progress)
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
			defer cancel()
			err := work(ctx)
			st.storageBusy.Store(false)
			st.post(func() {
				if !alive {
					return
				}
				working.Set(false)
				if err != nil {
					failed.Set(true)
					notice.Set(fmt.Sprintf(locales.BackupFailed(), err))
					return
				}
				notice.Set("")
				if done != nil {
					done()
				}
			})
		}()
	}

	ui.AlertDialog(confirm, locales.BackupConfirm(), message.Get,
		ui.AlertButton{Label: locales.Cancel()},
		ui.AlertButton{Label: locales.BackupMerge(), OnClick: func() {
			var merged domain.RestorePreview
			file, category := path, selected
			run(locales.BackupRestoring(), func(ctx context.Context) error {
				var err error
				merged, err = host.Manager.Restore(ctx, file, category)
				return err
			}, func() {
				notice.Set(fmt.Sprintf(locales.BackupRestored(), merged.Added, merged.Conflicts))
				st.refreshDBStats()
			})
		}})
	preview := func() {
		category := scope.Peek()
		var file string
		var result domain.RestorePreview
		run(locales.BackupChecking(), func(ctx context.Context) error {
			var err error
			file, err = host.Pick(false)
			if err != nil || file == "" {
				return err
			}
			result, err = host.Manager.PreviewRestore(ctx, file, category)
			return err
		}, func() {
			if file == "" {
				return
			}
			categoryName := ""
			for _, o := range choices {
				if category == o.value {
					categoryName = o.label
					break
				}
			}
			span := fmtDBDateSpan(result.OldestMS, result.NewestMS)
			switch {
			case result.Rows == 0:
				notice.Set(locales.BackupNoRecords())
			case result.Added == 0:
				notice.Set(fmt.Sprintf(locales.BackupAlreadyPresent(), span, result.Conflicts))
			default:
				msg := fmt.Sprintf(locales.BackupConfirmText(), filepath.Base(file), categoryName, span, result.Rows, result.Added, result.Conflicts)
				if result.OldestMS < domain.RetentionCutoff(time.Now(), st.retentionDays.Peek()) {
					msg += "\n\n" + locales.BackupRetentionNote()
				}
				message.Set(msg)
				path, selected = file, category
				confirm.Set(true)
			}
		})
	}
	setDir := func(choose bool) {
		var updated string
		run("", func(context.Context) error {
			var folder string
			var err error
			if choose {
				folder, err = host.Pick(true)
				if err != nil || folder == "" {
					return err
				}
			}
			if err := host.SetDir(folder); err != nil {
				return err
			}
			updated = host.Manager.BackupDir()
			return nil
		}, func() {
			if updated != "" {
				dir.Set(updated)
			}
		})
	}

	isDefault := func() bool {
		stats := st.dbStats.Get()
		return stats != nil && dir.Get() == domain.DefaultBackupDir(stats.Path)
	}
	save := func() {
		var saved string
		run(locales.BackupBusy(), func(ctx context.Context) error {
			var err error
			saved, err = host.Manager.Save(ctx)
			return err
		}, func() {
			notice.Set(fmt.Sprintf(locales.BackupSaved(), filepath.Base(saved)))
		})
	}
	ui.Watch(scope.Get, func(_, _ string) { notice.Set("") })
	ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Disabled(working).Children(func() {
		storageActionRow(st, locales.BackupDirectory(), func() {
			ui.Row().Style(stInlineLink, s.TextColor(colAccent), s.Align(s.Center), s.Gap(6), s.MinWidth(0), s.MaxWidth(250), s.Height(32)).Label(locales.BackupOpenFolder()).Tooltip(func() string { return locales.BackupOpenFolder() + "\n" + dir.Get() }).OnClick(func() {
				run("", func(context.Context) error { return host.ShowFolder() }, nil)
			}).Children(func() {
				ui.Icon(icoStorageFolder).Style(s.Width(16), s.Height(16), s.NoShrink(true))
				ui.Text(func() string {
					if isDefault() {
						return locales.BackupDefaultName()
					}
					return filepath.Base(dir.Get())
				}).Style(s.SingleLine(true), s.MinWidth(0))
			})
			ui.Text(locales.BackupChange()).Style(stInlineLink, s.NoShrink(true)).Label(locales.BackupChooseFolder()).Tooltip(locales.BackupMoveHelp()).OnClick(func() { setDir(true) })
			ui.Show(func() bool { return st.dbStats.Get() != nil && !isDefault() }, func() {
				ui.Box().Style(stIconBtn, s.Width(28), s.Height(28), s.NoShrink(true)).Label(locales.BackupDefaultFolder()).Tooltip(locales.BackupDefaultFolder()).OnClick(func() { setDir(false) }).Children(func() {
					ui.Icon(icoStorageReset).Style(s.Width(16), s.Height(16))
				})
			})
		}, func() { storageActionButton(locales.BackupNow(), save).Tooltip(locales.BackupFolderHelp()) })
		storageActionRow(st, locales.BackupRestoreScope(), func() {
			storageScope(st, locales.BackupRestoreScope(), choices, scope)
		}, func() { storageActionButton(locales.BackupPickFile(), preview) })
	})
	ui.Show(func() bool { return notice.Get() != "" }, func() {
		ui.Text(notice.Get).Style(stMuted, s.Width(s.Fill), s.LineHeight(1.4), s.When(failed, s.TextColor(colRose)))
	})
}
