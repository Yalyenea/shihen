//go:build darwin && !ios

package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"

	"github.com/ebitengine/purego"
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

// Lock notifications only cover transitions after launch. An app started
// behind the lock screen must not begin polling until the first unlock.
func lockedAtLaunch() bool {
	var copySession func() objc.ID
	purego.RegisterLibFunc(&copySession, purego.RTLD_DEFAULT, "CGSessionCopyCurrentDictionary")
	session := copySession()
	if session == 0 {
		return false
	}
	defer session.Send(objc.RegisterName("release"))
	key := objc.ID(objc.GetClass("NSString")).Send(objc.RegisterName("stringWithUTF8String:"), "CGSSessionScreenIsLocked")
	value := session.Send(objc.RegisterName("objectForKey:"), key)
	return value != 0 && objc.Send[bool](value, objc.RegisterName("boolValue"))
}
