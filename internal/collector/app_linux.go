//go:build linux && !android

package collector

import (
	"context"

	"errors"

	"net"
	"os"
	"path/filepath"
	"time"

	"shihen/internal/domain"
)

func probeWindow(ctx context.Context, path string, sway bool) (domain.Foreground, error) {
	c, err := (&net.Dialer{Timeout: 200 * time.Millisecond}).DialContext(ctx, "unix", path)
	if err != nil {
		return domain.Foreground{}, err
	}
	defer c.Close()
	if err := c.SetDeadline(time.Now().Add(300 * time.Millisecond)); err != nil {
		return domain.Foreground{}, err
	}
	return queryWindow(c, sway)
}

func (d *desktop) runApp(ctx context.Context, _ []domain.Cursor, emit func(domain.Event) error) error {
	path := os.Getenv("SWAYSOCK")
	sway := path != ""
	if !sway {
		sig, dir := os.Getenv("HYPRLAND_INSTANCE_SIGNATURE"), os.Getenv("XDG_RUNTIME_DIR")
		if filepath.IsLocal(sig) && filepath.Base(sig) == sig && filepath.IsAbs(dir) {
			path = filepath.Join(dir, "hypr", sig, ".socket.sock")
		}
	}
	if !filepath.IsAbs(path) {
		return waitStatus(ctx, emit, status("app_usage", "foreground", domain.Unsupported))
	}
	h := health{}
	if err := h.report(emit, status("app_usage", "idle", domain.Unsupported)); err != nil {
		return err
	}
	return poll(ctx, time.Second, func() error {
		if d.disabled()&domain.ActivityMonitor != 0 {
			return nil
		}
		f, err := probeWindow(ctx, path, sway)
		s := status("app_usage", "foreground", domain.Active)
		if err != nil {
			s.State = domain.Error
			s.Detail = "compositor_ipc"
			if errors.Is(err, os.ErrPermission) {
				s.State = domain.NeedsPermission
				s.Permission = domain.DesktopSession

			}
			f = domain.Foreground{ObservedAt: time.Now()}
		}
		if err = h.report(emit, s); err != nil {
			return err
		}
		return emit(domain.Event{Foreground: &f})
	})
}
