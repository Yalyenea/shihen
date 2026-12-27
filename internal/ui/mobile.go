package ui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"shihen/internal/domain"
	"shihen/internal/locales"
	"shihen/internal/remote"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type mobileDevices struct {
	monitor       *remote.Monitor
	router        *ui.Router
	view          *ui.Signal[*remote.View]
	host          MobileHost
	temperatures  *ui.Signal[bool]
	overviewItems *ui.Signal[domain.ResourceMask]
	apps          *ui.Signal[bool]
	homeScroll    ui.Element
}

type MobileHost struct {
	Scan             func(func(string))
	Paste            func() string
	ChosenLocale     func() string
	SetLocale        func(string)
	Theme            func() string
	SetTheme         func(string) error
	ShowTemperatures bool
	SetTemperatures  func(bool) error
	OverviewItems    domain.ResourceMask
	SetOverviewItems func(domain.ResourceMask) error
	Usage            func(context.Context) (domain.AppUsageWeek, error)
	UsageSettings    func(context.Context) error
	OnResume         func(func()) func()
}

func Mobile(m *remote.Monitor, host MobileHost) func() {
	// MyGo remounts the view on language changes. Keep the current route.
	router := ui.NewRouter("/")
	router.MaxKeepAlive = -1
	temperatures := ui.NewSignal(host.ShowTemperatures)
	overviewItems := ui.NewSignal(host.OverviewItems)
	apps := ui.NewSignal(false)
	return func() {
		c := ui.Current()
		bindTheme(c)
		c.Root().Style(s.Background(colCanvas))
		a := &mobileDevices{monitor: m, router: router, host: host, view: ui.NewSignal[*remote.View](nil), temperatures: temperatures, overviewItems: overviewItems, apps: apps}
		a.refresh()
		peers := ui.NewMemo(func() bool {
			path := router.Path()
			return path == "/" && !apps.Get() || strings.HasPrefix(path, "/device/") && path != "/device/"+remote.LocalID
		})
		ui.Show(func() bool { return peers.Get() && temperatures.Get() }, func() { ui.OnCleanup(m.RequestTemperatures()) })
		ui.Watch(peers.Get, func(active, _ bool) {
			m.Watch(active, 2)
			a.refresh()
		})
		done := make(chan struct{})
		ui.OnCleanup(func() { close(done); m.Watch(false, 0) })
		go func() {
			for {
				select {
				case <-done:
					return
				case <-m.Changes():
					c.Post(func() {
						path := router.Path()
						if peers.Peek() || path == "/share" || path == "/device/"+remote.LocalID {
							a.refresh()
						}
					})
				}
			}
		}()
		a.router.View(func(r *ui.Route) {
			switch {
			case r.Match("/"):
				a.home()
			case r.Match("/settings"):
				a.settings()
			case r.Match("/share"):
				a.share()
			case r.Match("/scan"), r.Match("/add"):
				a.editor(remote.Device{Direct: true}, r.Path() == "/scan")
			case r.Match("/device/{id}"):
				a.detail(r.Param("id"))
			case r.Match("/edit/{id}"):
				a.editor(deviceRow(a.view.Peek(), r.Param("id")).Device, false)
			}
		}).Style(s.Width(s.Fill), s.Height(s.Fill))
	}
}

func (a *mobileDevices) refresh() {
	v := a.monitor.View(time.Now(), nil)
	a.view.Set(&v)
}

var (
	phoneTitle  = s.Of(s.FontSize(25), s.FontWeight(s.Semibold), s.TextColor(colInk), s.MinWidth(0), s.SingleLine(true))
	phoneNote   = s.Of(s.FontSize(14), s.TextColor(colMuted))
	phoneAction = s.Of(s.MinHeight(46), s.MinWidth(44), s.Align(s.Center), s.Justify(s.Center), s.Gap(7), s.TextColor(colAccent), s.FontSize(16), s.FontWeight(s.Medium), s.Pressed(s.Opacity(.55)))
	phoneScan   = systemGlyph("M3 8V5Q3 3 5 3H8M16 3H19Q21 3 21 5V8M21 16V19Q21 21 19 21H16M8 21H5Q3 21 3 19V16M3 12H21")
	phoneAdd    = systemGlyph("M12 4V20M4 12H20")
	phoneShare  = systemGlyph("M12 15V3M7 8L12 3L17 8M5 11H4V21H20V11H19")
)

func phoneButton(label string, icon *ui.SVG, fn func()) ui.Element {
	return ui.Row().Style(phoneAction).Label(label).Role(ui.RoleButton).Focusable().OnClick(fn).Children(func() {
		if icon != nil {
			ui.Icon(icon).Style(s.Width(22), s.Height(22))
		}
		ui.Text(label).Style(s.NoWrap(true))
	})
}

func primaryPhoneButton(label string, icon *ui.SVG, fn func()) ui.Element {
	return phoneButton(label, icon, fn).Style(s.Width(s.Fill), s.Height(52), s.Radius(15), s.Background(colAccent), s.TextColor(systemOnAccent))
}

func (a *mobileDevices) page(title string, action, body func()) {
	size := ui.Current().Size()
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Background(colCanvas)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.MaxWidth(640), s.Align(s.Center), s.Padding(10, 20, 8, 8), s.Gap(4)).Children(func() {
			if title == "" {
				ui.Row().Style(s.MinWidth(0), s.Grow(1), s.Gap(12), s.Padding(0, 0, 0, 12)).Children(func() {
					for _, tab := range []choice[bool]{{false, locales.Overview()}, {true, locales.Apps()}} {
						if tab.value && a.host.Usage == nil {
							continue
						}
						phoneButton(tab.label, nil, func() {
							a.apps.Set(tab.value)
							a.homeScroll.ScrollTo(0, 0)
						}).Style(s.FontSize(20), s.TextColor(colMuted),
							s.When(func() bool { return size.Get().Width < 360 }, s.FontSize(17)),
							s.When(func() bool { return a.apps.Get() == tab.value }, s.TextColor(colInk), s.FontWeight(s.Bold)))
					}
				})
			} else {
				ui.Box().Style(phoneAction).Role(ui.RoleButton).Label(locales.Back()).OnClick(a.router.Back).Children(func() {
					ui.Icon(icoChevronLeft).Style(s.Width(22), s.Height(22))
				})
				ui.Text(title).Style(phoneTitle, s.Grow(1), s.FontSize(22))
			}
			if action != nil {
				action()
			}
		})
		scroll := ui.ScrollView().Style(s.Width(s.Fill), s.MaxWidth(640), s.MinHeight(0), s.Grow(1))
		if title == "" {
			a.homeScroll = scroll
			ui.Watch(a.apps.Get, func(apps, _ bool) {
				if apps {
					scroll.ScrollSnap(0)
				} else {
					scroll.ScrollSnap(s.SnapProximity)
				}
			})
		}
		scroll.Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(10, 22, 40, 22), s.Gap(30)).Children(body)
		})
	})
}

func (a *mobileDevices) home() {
	open := func() { a.router.Push("/add") }
	devices := ui.NewMemoFunc(func() []remote.Device {
		var list []remote.Device
		for _, row := range a.view.Get().Rows {
			if row.ID != remote.LocalID || row.OS == "android" {
				list = append(list, row.Device)
			}
		}
		return list
	}, slices.Equal[[]remote.Device])
	a.page("", func() {
		ui.Show(func() bool { return !a.apps.Get() && len(devices.Get()) > 0 }, func() {
			if deviceRow(a.view.Peek(), remote.LocalID).OS == "android" {
				ui.Box().Style(phoneAction, s.When(func() bool { return a.view.Get().Sharing }, s.TextColor(colTeal))).
					Label(locales.DeviceSharePhone()).Role(ui.RoleButton).OnClick(func() { a.router.Push("/share") }).Children(func() {
					ui.Icon(phoneShare).Style(s.Width(22), s.Height(22))
				})
			}
		})
		ui.Box().Style(phoneAction).Label(locales.Settings()).Role(ui.RoleButton).OnClick(func() { a.router.Push("/settings") }).Children(func() {
			ui.Icon(icoSettings).Style(s.Width(21), s.Height(21))
		})
		ui.Show(func() bool { return !a.apps.Get() && len(devices.Get()) > 0 }, func() {
			ui.Box().Style(phoneAction).Label(locales.RemoteAdd()).Role(ui.RoleButton).OnClick(open).Children(func() {
				ui.Icon(phoneAdd).Style(s.Width(24), s.Height(24))
			})
		})
	}, func() {
		ui.Show(a.apps.Get, a.usage, func() {
			ui.DynamicOn(func() error { return a.view.Get().Err }, func(err error) {
				if err != nil {
					ui.Text(deviceError(err)).Style(phoneNote, s.TextColor(colRose))
				}
			})
			ui.Dynamic(func() {
				list := devices.Get()
				if len(list) == 0 {
					phoneWelcome(func() { a.router.Push("/scan") }, open)
					return
				}
				a.overview(list)
				if len(list) == 1 && list[0].ID == remote.LocalID {
					primaryPhoneButton(locales.RemoteScan(), phoneScan, func() { a.router.Push("/scan") })
					phoneButton(locales.RemoteLink(), nil, open).Style(s.AlignSelf(s.Center))
				}
			})
		})
	})
}

func phoneWelcome(scan, add func()) {
	height := ui.Current().Size()
	ui.Column().Style(s.Width(s.Fill), s.MaxWidth(380), s.AlignSelf(s.Center), s.Align(s.Center), s.Gap(18),
		s.Dynamic(func() s.Attr { return s.Padding(max(0, (height.Get().Height-492)*.38), 12, 0, 12) })).Children(func() {
		ui.DynamicOn(func() bool { return ui.Current().Theme().Dark }, func(dark bool) {
			logo := appLogo
			if dark {
				logo = appLogoDark
			}
			ui.Image(logo).Style(s.Width(88), s.Height(88))
		})
		ui.Text("Shihen").Style(phoneTitle, s.FontSize(31), s.LetterSpacing(-.8))
		ui.Spacer().Style(s.Height(16))
		primaryPhoneButton(locales.RemoteScan(), phoneScan, scan)
		phoneButton(locales.RemoteLink(), nil, add)
	})
}

func phoneSnapshot(current func() remote.Row) *ui.Signal[*domain.Snapshot] {
	snap := ui.NewSignal[*domain.Snapshot](nil)
	ui.Watch(func() *domain.SystemPoint { return current().Latest() }, func(p, _ *domain.SystemPoint) {
		if p != nil {
			snap.Set(&domain.Snapshot{Recent: current().Recent, AsOfMS: p.AtMS})
		} else {
			snap.Set(nil)
		}
	})
	return snap
}

func (a *mobileDevices) detail(id string) {
	current := func() remote.Row {
		row := deviceRow(a.view.Get(), id)
		if !a.temperatures.Get() {
			row.Info.BatteryTemp = nil
		}
		return row
	}
	title := current().Name
	if id == remote.LocalID {
		title = locales.DevicePhone()
	}
	tabID := ui.NewSignal("live")
	a.page(title, func() {
		if id == remote.LocalID {
			phoneButton(locales.DeviceSharePhone(), nil, func() { a.router.Push("/share") })
		} else {
			phoneButton(locales.AcctEdit(), nil, func() { a.router.Push("/edit/" + id) })
		}
	}, func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(15), s.Wrap(true)).Children(func() {
			for _, tab := range []choice[string]{{"live", locales.Live()}, {"info", locales.DeviceInfo()}, {"network", locales.Network()}} {
				phoneButton(tab.label, nil, func() { tabID.Set(tab.value) }).Style(s.TextColor(colMuted),
					s.When(func() bool { return tabID.Get() == tab.value }, s.TextColor(colAccent), s.FontWeight(s.Bold)))
			}
		})
		ui.DynamicOn(tabID.Get, func(tab string) {
			switch tab {
			case "info":
				deviceInfo(current, true)
				return
			case "network":
				a.network(current)
				return
			}
			ui.Show(func() bool { return current().Latest() != nil }, func() {
				ui.Text(func() string {
					r := current()
					labels := []string{}
					if r.ID != remote.LocalID {
						labels = append(labels, r.Address)
					}
					if os := deviceOS(r.OS); os != "" {
						labels = append(labels, os)
					}
					return strings.Join(append(labels, locales.LiveWindow()), "  ·  ")
				}).Style(phoneNote, s.Width(s.Fill))
				ui.Show(func() bool { return current().OS == "android" }, func() { phoneVitals(current) })
				a.phoneReadings(current, true)
			}, func() {
				ui.Text(func() string {
					r := current()
					if r.Err != nil {
						return deviceError(r.Err)
					}
					return deviceStatus(r)
				}).Style(phoneNote, s.Width(s.Fill))
				ui.Show(func() bool { return current().Err != nil }, func() {
					phoneButton(locales.RemoteRetry(), icoRefresh, func() { a.monitor.Retry(id); a.refresh() })
				})
			})
		})
	})
}

func (a *mobileDevices) phoneReadings(current func() remote.Row, detail bool) {
	snap := phoneSnapshot(current)
	latest := func() *domain.SystemPoint { return latestSystem(snap.Get()) }
	ui.DynamicOn(func() domain.ResourceMask { return deviceResources(latest()) }, func(mask domain.ResourceMask) {
		if mask == 0 {
			return
		}
		usage := []struct {
			kind domain.ResourceMask
			name string
			line liveSeries
		}{{domain.CPU, "CPU", cpuUsage}, {domain.Memory, locales.Memory(), ramUsage}, {domain.GPU, "GPU", gpuUsage}}
		var lines []liveSeries
		for _, item := range usage {
			if mask&item.kind != 0 {
				lines = append(lines, item.line)
			}
		}
		if len(lines) > 0 {
			ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
				ui.Box().Style(s.Width(s.Fill), s.Columns(s.Repeat(len(lines), s.Fr(1))), s.Gap(6)).Children(func() {
					for _, item := range usage {
						if mask&item.kind == 0 {
							continue
						}
						ui.Column().Style(s.MinWidth(0), s.Gap(3)).Children(func() {
							ui.Text(item.name).Style(phoneNote, s.FontWeight(s.Medium), s.TextColor(item.line.color))
							ui.Text(func() string { return fmtPct(item.line.value(latest())) }).Style(stKPIVal, s.FontSize(21))
							t := func() string { return componentTemperature(current(), item.kind) }
							ui.Show(func() bool { return a.temperatures.Get() && t() != "" }, func() { ui.Text(t).Style(phoneNote) })
						})
					}
				})
				height := float32(52)
				if detail {
					height = 128
				}
				livePlot{height: s.Height(height), fixedMax: 100, grid: detail}.draw(snap, locales.DeviceOverview(), lines...)
				if !detail {
					return
				}
				ui.Text(func() string {
					p := latest()
					if p == nil {
						return ""
					}
					var parts []string
					if p.CPUCores > 0 {
						parts = append(parts, fmt.Sprintf(locales.CpuCoreCount(), p.CPUCores))
					}
					if p.MemUsed != nil && p.MemTotal != nil {
						parts = append(parts, locales.Memory()+" "+fmtBytes(*p.MemUsed)+" / "+fmtBytes(*p.MemTotal))
					}
					if p.GPUMemUsed != nil {
						parts = append(parts, fmt.Sprintf(locales.VideoMemory(), fmtBytes(*p.GPUMemUsed)))
					}
					return strings.Join(parts, "  ·  ")
				}).Style(phoneNote, s.Width(s.Fill))
			})
		}
		if mask&domain.Network != 0 {
			phoneRates(snap, locales.Network(), locales.Download(), locales.Upload(), netDown, netUp, detail)
		}
		if mask&domain.Disk != 0 && (detail || mask == domain.Disk) {
			phoneRates(snap, locales.DiskIO(), locales.Read(), locales.Write(), diskRead, diskWrite, detail)
		}
	})
	ui.Show(func() bool {
		p := latest()
		return p != nil && p.DiskTotal != nil && p.DiskUsed != nil && (detail || deviceResources(p) == 0)
	}, func() {
		ui.Text(func() string {
			p := latest()
			if p == nil || p.DiskTotal == nil || p.DiskUsed == nil {
				return ""
			}
			return locales.Disk() + "  " + fmtDiskBytes(*p.DiskUsed) + " / " + fmtDiskBytes(*p.DiskTotal)
		}).Style(phoneNote)
	})
}

func phoneRates(snap *ui.Signal[*domain.Snapshot], title, left, right string, first, second liveSeries, detail bool) {
	latest := func() *domain.SystemPoint { return latestSystem(snap.Get()) }
	ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
		if detail {
			ui.Text(title).Style(stSecTitle, s.FontSize(18))
		}
		ui.Box().Style(s.Width(s.Fill), s.Columns(s.Repeat(2, s.Fr(1))), s.Gap(8)).Children(func() {
			rate := func(name string, line liveSeries) {
				ui.Column().Style(s.Gap(3)).Children(func() {
					ui.Text(name).Style(phoneNote, s.TextColor(line.color))
					ui.Text(func() string {
						if p := latest(); p != nil {
							return fmtRateBPS(line.value(p))
						}
						return "—"
					}).Style(stNum, s.FontSize(16))
				})
			}
			rate(left, first)
			rate(right, second)
		})
		if detail {
			livePlot{height: s.Height(82), grid: true}.draw(snap, title, first, second)
		}
	})
}
