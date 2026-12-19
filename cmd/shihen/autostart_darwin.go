//go:build darwin && !ios

package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"

	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo"
)

// Older releases used a LaunchAgent. On macOS 12 MyGo still uses that path.
func migrateLoginItem() error {
	if objc.GetClass("SMAppService") == 0 {
		return nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	path := filepath.Join(home, "Library", "LaunchAgents", "com.shihen.app.plist")
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !bytes.Contains(data, []byte("Shihen.app/Contents/MacOS/Shihen</string>")) ||
		!bytes.Contains(data, []byte("<string>--background</string>")) {
		return nil
	}
	if !mygo.App.OpenAtLogin() {
		if err := mygo.App.SetOpenAtLogin(true); err != nil {
			return err
		}
	}
	return os.Remove(path)
}
