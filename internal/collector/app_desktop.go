//go:build (darwin && !ios) || windows

package collector

import (
	"context"
	"time"

	"github.com/egoist/mygo"
	"shihen/internal/domain"
)

func (d *desktop) watchForeground(ctx context.Context, emit func(domain.Event) error) error {
	paused := &d.paused
	boundary := make(chan time.Time, 1)
	suspend := func(bit uint32) func() {
		return func() {
			paused.Or(bit)
			select {
			case boundary <- time.Now():
			default:
			}
		}
	}
	defer mygo.Power.OnSuspend(suspend(1))()
	defer mygo.Power.OnLockScreen(suspend(2))()
	defer mygo.Power.OnResume(func() { paused.And(^uint32(1)) })()
	defer mygo.Power.OnUnlockScreen(func() { paused.And(^uint32(2)) })()

	h := health{}
	sample := func() error {
		if d.disabled()&domain.ActivityMonitor != 0 {
			return nil
		}
		if paused.Load() != 0 || !mygo.App.IsReady() {
			return nil
		}
		// RunOnMain can outlive shutdown. No UI callback waits on the service.
		ready := make(chan domain.Foreground, 1)
		go func() {
			defer close(ready)
			mygo.RunOnMain(func() {
				if ctx.Err() == nil && paused.Load() == 0 && d.disabled()&domain.ActivityMonitor == 0 {
					ready <- foreground()
				}
			})
		}()
		var f domain.Foreground
		select {
		case <-ctx.Done():
			return nil
		case v, ok := <-ready:
			if !ok {
				return nil
			}
			f = v
		}
		if err := h.report(emit, status("app_usage", "foreground", domain.Active)); err != nil {
			return err
		}
		if paused.Load() != 0 || len(boundary) != 0 {
			return nil
		}
		return emit(domain.Event{Foreground: &f})
	}
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for ctx.Err() == nil {
		if err := sample(); err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return nil
		case at := <-boundary:
			if err := emit(domain.Event{Foreground: &domain.Foreground{ObservedAt: at}}); err != nil {
				return err
			}
		case <-tick.C:
		}
	}
	return nil
}
