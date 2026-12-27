//go:build !android && !ios

package main

import (
	"errors"
	"os"
	"time"

	"github.com/egoist/mygo"
	"shihen/internal/locales"
)

func outputScreenshot(data []byte, save bool) (bool, error) {
	if !save {
		return true, mygo.Clipboard.WriteImage(data)
	}
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
		Title:       locales.ShotSave(),
		DefaultPath: "Shihen-" + time.Now().Format("2006-01-02-150405") + ".png",
		Filters:     []mygo.FileFilter{{Name: "PNG", Extensions: []string{"png"}}},
	})
	if errors.Is(err, mygo.ErrCanceled) {
		return false, nil
	}
	if err != nil || path == "" {
		return false, err
	}
	return true, os.WriteFile(path, data, 0600)
}
