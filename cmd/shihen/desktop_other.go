//go:build !linux || android

package main

import (
	"context"

	"github.com/egoist/mygo"
)

func prepareTrayFlyout(int) func() { return nil }

func desktopTheme(_ context.Context, mode string, _ *mygo.Tray) func(string) {
	applyThemeSource(mode)
	return applyThemeSource
}
