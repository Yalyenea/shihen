//go:build linux && !android

package collector

import (
	"context"
	"golang.org/x/sys/unix"
	"path/filepath"
	"shihen/internal/domain"
)

func (d *desktop) runKeys(ctx context.Context, _ []domain.Cursor, emit func(domain.Event) error) error {
	s := status("key_stats", "keyboard", domain.Unsupported)
	devices, _ := filepath.Glob("/dev/input/by-path/*-event-kbd")
	for _, path := range devices {
		if unix.Access(path, unix.R_OK) == nil {
			s = status("key_stats", "keyboard", domain.Unsupported)
			s.Detail = "evdev_not_implemented"
			break
		}
		s.State = domain.NeedsPermission
		s.Permission = domain.KeyboardDevice

	}
	return waitStatus(ctx, emit, s)
}
