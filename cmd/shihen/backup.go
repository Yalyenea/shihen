//go:build !android && !ios

package main

import (
	"errors"
	"os"

	"github.com/egoist/mygo"
	"shihen/internal/locales"
	"shihen/internal/service"
	shihenui "shihen/internal/ui"
)

func backupHost(manager *service.Backups, parent func() *mygo.Window, saveDir func(string) error) *shihenui.BackupHost {
	return &shihenui.BackupHost{
		Manager: manager,
		Pick: func(folder bool) (string, error) {
			opts := mygo.OpenDialogOptions{
				Parent: parent(), DefaultPath: manager.BackupDir(), Directory: folder,
				CreateDirectories: folder, Title: locales.BackupChooseFolder(),
			}
			if !folder {
				opts.Title = locales.BackupPickFile()
				opts.Filters = []mygo.FileFilter{{Name: locales.BackupFileType(), Extensions: []string{"db", "gz"}}}
			}
			paths, err := mygo.Dialog.Open(opts)
			if errors.Is(err, mygo.ErrCanceled) || (err == nil && len(paths) == 0) {
				return "", nil
			}
			if err != nil {
				return "", err
			}
			return paths[0], nil
		},
		ShowFolder: func() error {
			dir := manager.BackupDir()
			if err := os.MkdirAll(dir, 0700); err != nil {
				return err
			}
			return mygo.Shell.OpenPath(dir)
		},
		SetDir: func(dir string) error {
			previous := manager.BackupDir()
			if err := manager.SetBackupDir(dir); err != nil {
				return err
			}
			if err := saveDir(dir); err != nil {
				return errors.Join(err, manager.SetBackupDir(previous))
			}
			return nil
		},
	}
}
