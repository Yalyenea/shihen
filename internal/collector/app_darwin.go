//go:build darwin && !ios

package collector

import (
	"context"
	"time"

	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo"
	"shihen/internal/domain"
)

func foreground() (result domain.Foreground) {
	withAutoreleasePool(func() { result = readForeground() })
	return result
}

func readForeground() domain.Foreground {
	ws := objc.ID(objc.GetClass("NSWorkspace")).Send(objc.RegisterName("sharedWorkspace"))
	app := ws.Send(objc.RegisterName("frontmostApplication"))
	f := domain.Foreground{ObservedAt: time.Now(), IdleMS: new(mygo.Power.IdleTime().Milliseconds())}
	if app != 0 {
		f.AppID = text(uintptr(app.Send(objc.RegisterName("bundleIdentifier"))))
		f.Name = text(uintptr(app.Send(objc.RegisterName("localizedName"))))
		if f.Name == "" {
			f.Name = f.AppID
		}
		if f.AppID == "" && f.Name != "" {
			f.AppID = "mac:" + f.Name
		}
	}
	return f
}

func (d *desktop) runApp(ctx context.Context, _ []domain.Cursor, emit func(domain.Event) error) error {
	if coreFoundation() == 0 || poolClass() == 0 {
		return waitStatus(ctx, emit, status("app_usage", "foreground", domain.Unsupported))
	}
	return d.watchForeground(ctx, emit)
}
