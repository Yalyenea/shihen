//go:build android || ios

package main

import (
	"context"
	"log"
	"path/filepath"
	"runtime"

	"shihen/internal/domain"
	"shihen/internal/locales"
	"shihen/internal/phone"
	shihenui "shihen/internal/ui"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/camera"
	"github.com/egoist/mygo/plugins/permissionflow"
	"github.com/egoist/mygo/plugins/preferences"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func main() {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	mygo.App.WhenReady(func() {
		base, err := mygo.App.Path(mygo.PathUserData)
		if err != nil {
			mygo.NewWindow(mygo.WindowOptions{Content: ui.View(func() { ui.Text(locales.UserDataError()) })})
			return
		}
		var win *mygo.Window
		scan := func(receive func(string)) { scanCode(win, receive) }
		var mode mygo.ThemeSource
		if preferences.Get("theme", &mode) {
			mygo.Theme.SetSource(mode)
		}
		var temperatures bool
		preferences.Get("showTemperatures", &temperatures)
		overview := domain.CPU | domain.Memory | domain.Disk | domain.Power
		preferences.Get("overviewItems", &overview)
		host := shihenui.MobileHost{
			Scan: scan, Paste: mygo.Clipboard.ReadText,
			ShowTemperatures: temperatures,
			SetTemperatures:  func(show bool) error { return preferences.Set("showTemperatures", show) },
			OverviewItems:    overview,
			SetOverviewItems: func(items domain.ResourceMask) error { return preferences.Set("overviewItems", items) },
			ChosenLocale:     mygo.App.ChosenLocale, SetLocale: mygo.App.SetLocale,
			Theme: func() string { return string(mygo.Theme.Source()) },
			SetTheme: func(next string) error {
				if err := preferences.Set("theme", next); err != nil {
					return err
				}
				mygo.Theme.SetSource(mygo.ThemeSource(next))
				return nil
			},
		}
		var sensor phone.Sensor
		if runtime.GOOS == "android" {
			sensor, err = phone.NewSensor()
			if err != nil {
				log.Fatal(err)
			}
			host.Usage = func(ctx context.Context) (domain.AppUsageWeek, error) {
				return phone.Usage(ctx, sensor)
			}
			host.UsageSettings = sensor.OpenUsageSettings
			host.OnResume = mygo.Power.OnResume
		}
		devices := phone.New(ctx, filepath.Join(base, "devices.json"), deviceVault{mygo.Secrets}, sensor)
		win = mygo.NewWindow(mygo.WindowOptions{
			Title:   "Shihen",
			Content: ui.View(shihenui.Mobile(devices, host)),
		})
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

func scanCode(win *mygo.Window, receive func(string)) {
	c := ui.Current()
	ctx, cancel := context.WithCancel(context.Background())
	ui.OnCleanup(cancel)
	status := ui.NewSignal(permissionflow.NotDetermined)
	check := func(request bool) {
		var result permissionflow.Status
		var err error
		if request {
			result, err = permissionflow.Request(ctx, permissionflow.Camera)
		} else {
			result, err = permissionflow.Check(permissionflow.Camera)
		}
		if err != nil || result != permissionflow.Granted {
			result = permissionflow.Denied
		}
		c.Post(func() {
			if ctx.Err() == nil {
				status.Set(result)
			}
		})
	}
	go check(true)
	ui.OnCleanup(mygo.Power.OnResume(func() {
		c.Post(func() {
			if ctx.Err() == nil && status.Peek() == permissionflow.Denied {
				go check(false)
			}
		})
	}))
	ui.DynamicOn(status.Get, func(state permissionflow.Status) {
		if state == permissionflow.NotDetermined {
			return
		}
		if state == permissionflow.Granted {
			cam, err := camera.New(win, camera.Options{OnCode: func(code camera.Code) {
				c.Post(func() {
					if ctx.Err() == nil {
						receive(code.Text)
					}
				})
			}})
			if err == nil {
				ui.OnCleanup(cam.Destroy)
				ui.WebView(cam).Style(s.Width(s.Fill), s.Height(s.Fill))
				return
			}
		}
		ui.Text(locales.RemoteCamera()).Style(s.TextColor(s.Palette.TextMuted))
		ui.Button(locales.OpenSettings()).OnClick(func() { go permissionflow.OpenSettings(permissionflow.Camera) })
	})
}
