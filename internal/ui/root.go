package ui

import (
	"slices"

	"shihen/assets/icons"
	"shihen/internal/domain"
	"shihen/internal/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Boot wraps Root with a quiet startup/error view so the window opens immediately.
// If sharedSnap is non-nil, updates written to sharedSnap are also visible to the menubar flyout.
func Boot(
	dash *ui.Signal[domain.Dashboard],
	sharedSnap *ui.Signal[*domain.Snapshot],
	errMsg *ui.Signal[string],
	initialTray TrayConfig,
	onSnapshot func(*domain.Snapshot),
	onTrayChange func(TrayConfig),
	host HostActions,
) func() {
	state := newWindowState(sharedSnap, initialTray, onTrayChange, host)
	return func() {
		c := ui.Current()
		bindTheme(c)
		c.Root().Style(s.Background(colCanvas))

		ui.Dynamic(func() {
			if msg := errMsg.Get(); msg != "" {
				ui.Column().Style(
					s.Width(s.Fill),
					s.Height(s.Fill),
					s.Align(s.Center),
					s.Justify(s.Center),
					s.Gap(8),
					s.Padding(32),
				).Children(func() {
					ui.Text(locales.FailedStartup()).Style(stSecTitle)
					ui.Text(msg).Style(stMuted)
				})
				return
			}
			d := dash.Get()
			if d == nil {
				ui.Column().Style(
					s.Width(s.Fill),
					s.Height(s.Fill),
					s.Align(s.Center),
					s.Justify(s.Center),
				).Children(func() {
					ui.Text("Shihen").Style(stSecTitle, s.FontSize(18))
				})
				return
			}
			mountDashboard(c, d, state, onSnapshot, host)
		})
	}
}

// Root returns the MyGo native view function bound to Dashboard.
func Root(dash domain.Dashboard) func() {
	return RootWithHost(dash, HostActions{})
}

// RootWithHost returns the MyGo native view function with custom host actions (used by tests).
func RootWithHost(dash domain.Dashboard, host HostActions) func() {
	state := newWindowState(nil, DefaultTrayConfig(), nil, host)
	return func() {
		c := ui.Current()
		bindTheme(c)
		c.Root().Style(s.Background(colCanvas))
		mountDashboard(c, dash, state, nil, host)
	}
}

func mountDashboard(c *ui.Context, dash domain.Dashboard, state *windowState, onSnapshot func(*domain.Snapshot), host HostActions) {
	st := &appState{windowState: state, dash: dash, host: host}
	// Live frames share read-only history. Subscribe tables to the query
	// revision so that chart layouts aren't rebuilt on every clock tick.
	historySnapshot := func() *domain.Snapshot {
		f := st.snap.Get()
		if f == nil || f.Selected == 0 {
			return f
		}
		if f.Selected != st.selectedRange.Get() || f.Selected == domain.Custom && !isCustomBounds(st.rangeState, f.CustomFromMS, f.CustomToMS) {
			pending := *f
			pending.History = nil
			return &pending
		}
		return f
	}
	st.historyFrame = ui.NewMemoFunc(historySnapshot, func(a, b *domain.Snapshot) bool {
		if a == nil || b == nil {
			return a == b
		}
		if a.HistoryRevision != b.HistoryRevision || (a.History == nil) != (b.History == nil) ||
			a.KeyboardEnabled != b.KeyboardEnabled || !slices.Equal(a.Status, b.Status) {
			return false
		}
		if a.Current == nil || b.Current == nil {
			return a.Current == b.Current
		}
		return a.Current.AppID == b.Current.AppID
	})
	// The engine replaces the entire immutable slice on an activity refresh.
	st.activityDays = ui.NewMemoFunc(func() []domain.ActivityDay {
		if snap := st.snap.Get(); snap != nil {
			return snap.ActivityDays
		}
		return nil
	}, func(a, b []domain.ActivityDay) bool { return len(a) == len(b) && (len(a) == 0 || &a[0] == &b[0]) })
	st.accountViews = ui.NewMemoFunc(func() []domain.AccountView {
		if snap := st.snap.Get(); snap != nil {
			return snap.Accounts
		}
		return nil
	}, func(a, b []domain.AccountView) bool { return len(a) == len(b) && (len(a) == 0 || &a[0] == &b[0]) })
	st.rangeState.target = dash
	ui.Watch(st.page.Get, st.switchPageRange)
	st.systemHistory = ui.NewMemoFunc(historySnapshot, func(a, b *domain.Snapshot) bool {
		if a == nil || b == nil {
			return a == b
		}
		return a.History == b.History
	})
	st.startBridge(c, onSnapshot)
	st.bindDevices()
	st.bindHistory(c)
	st.shoot = bindScreenshot(host.Screenshot)

	if st.host.NavSignal != nil {
		ui.Watch(st.host.NavSignal.Get, func(target, _ Destination) {
			if target.Page != "" {
				st.openDestination(target)
				st.host.NavSignal.Set(Destination{})
			}
		})
	}

	ui.Watch(func() bool { return st.pageEnabled(st.page.Get(), st.disabled()) }, func(enabled, _ bool) {
		if !enabled {
			st.openSettings(settingsMonitor)
		}
	})

	ui.Shortcut(ui.Cmd, ui.Key1, func() { st.page.Set(PageOverview) })
	ui.Shortcut(ui.Cmd, ui.Key2, func() { st.navigate(PageSystem) })
	ui.Shortcut(ui.Cmd, ui.Key3, func() { st.page.Set(PageApps) })
	ui.Shortcut(ui.Cmd, ui.Key4, func() { st.page.Set(PageKeys) })
	ui.Shortcut(ui.Cmd, ui.Key5, func() { st.page.Set(PageAI) })
	ui.Shortcut(ui.Cmd, ui.Key6, func() { st.page.Set(PageSettings) })
	ui.Shortcut(ui.Cmd, ui.KeyComma, func() { st.page.Set(PageSettings) })
	ui.Shortcut(ui.Cmd, ui.KeyB, func() { st.toggleSidebar() })

	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		ui.DynamicOn(st.disabled, func(off domain.ResourceMask) { renderTopBar(st, off) })

		ui.Row().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Align(s.Stretch)).Children(func() {
			ui.Show(st.sidebarOpen, func() {
				ui.DynamicOn(st.disabled, func(off domain.ResourceMask) { renderSidebar(st, off) })
			})
			renderMainCanvas(st)
		})
	})
}

var appLogo = ui.MustParseSVG(icons.Logo)
var appLogoDark = ui.MustParseSVG(icons.LogoDark)

func navigationLogo() {
	c := ui.Current()
	ui.DynamicOn(func() bool { return c.Theme().Dark }, func(dark bool) {
		logo := appLogo
		if dark {
			logo = appLogoDark
		}
		ui.Image(logo).Style(s.Width(18), s.Height(18), s.NoShrink(true))
	})
}

func (item navItem) title() string {
	if item.ID == PageOverview {
		return "Shihen"
	}
	return item.Label
}

// Center navigation when space permits. Native controls can occupy either
// edge and change size when the window enters or exits full screen.
func renderTopBar(st *appState, off domain.ResourceMask) {
	bar := ui.Current().TitleBar()
	size := ui.Current().Size()
	const actionsWidth = 2*28 + 18 // Screenshot, collection status and trailing padding.
	available := func() float32 {
		b := bar.Get()
		return size.Get().Width - b.Left - b.Right
	}
	compact := func() bool { return available() < 720 }
	tight := func() bool { return available() < 565 }
	iconsOnly := func() bool { return available() < 485 }

	ui.Box().DragWindow().Style(s.Dynamic(func() s.Attr {
		b := bar.Get()
		h := max(b.Height, float32(52))
		return s.Of(
			s.Width(s.Fill),
			s.Height(h),
			s.NoShrink(true),
			s.Columns(s.Tracks(s.Fr(1).Min(max(112, b.Left+106)), s.FitContent(), s.Fr(1).Min(b.Right+actionsWidth))),
			s.Align(s.Center),
		)
	})).Children(func() {
		ui.Row().Style(s.Dynamic(func() s.Attr {
			b := bar.Get()
			left := b.Left + 14
			if b.Left == 0 {
				left = 20
			}
			return s.Of(s.Width(s.Fill), s.Padding(0, 0, 0, left), s.Align(s.Center))
		})).Children(func() {
			ui.Box().Style(stIconBtn).Label(locales.ToggleSidebar()).Tooltip(locales.SidebarShortcut(ui.ShortcutText(ui.Cmd, ui.KeyB))).OnClick(func() {
				st.toggleSidebar()
			}).Children(func() {
				ui.Icon(icoSidebar).Style(s.Width(17), s.Height(17))
			})
			historyButtons(st, tight)
		})

		ui.Box().Style(s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			ui.Show(func() bool { return !st.sidebarOpen.Get() }, func() {
				ui.Row().Style(s.Gap(10), s.When(compact, s.Gap(2)), s.Align(s.Center)).Children(func() {
					for _, item := range st.navItems(off) {
						ui.Row().Style(
							stTopTab, s.Align(s.Center), s.Gap(6),
							s.When(compact, s.Padding(6, 6), s.FontSize(13)),
							s.When(tight, s.Padding(6, 2), s.FontSize(12), s.Gap(4)),
							s.When(iconsOnly, s.Padding(6, 5)),
							s.When(func() bool { return st.page.Get() == item.ID }, stTopTabActive),
						).Label(item.Label).Tooltip(item.Label + "  " + item.Shortcut).OnClick(func() {
							st.navigate(item.ID)
						}).Children(func() {
							if item.ID == PageOverview {
								navigationLogo()
							}
							ui.Show(func() bool { return item.Icon != nil && iconsOnly() }, func() {
								ui.Icon(item.Icon).Style(s.Width(17), s.Height(17))
							}, func() {
								ui.Text(item.title()).Style(s.NoWrap(true))
							})
						})
					}
				})
			})
		})

		ui.Row().Style(s.Width(s.Fill), s.Dynamic(func() s.Attr {
			return s.Padding(0, bar.Get().Right+18, 0, 0)
		}), s.Justify(s.End), s.Align(s.Center)).Children(func() {
			screenshotButton(st.shoot)
			ui.Dynamic(func() {
				issue := firstHealthIssue(st.historyFrame.Get(), off)
				var summary string
				if st.devices != nil {
					summary = st.deviceHealth.Get().summary
				}
				if issue != nil && (summary == "" || st.page.Get() != PageSystem || st.sysTab.Get() != sysTabDevices) {
					summary = issueSummaryText(*issue)
				} else {
					issue = nil
				}
				if summary == "" {
					return
				}
				ui.Box().Style(
					s.Width(28),
					s.Height(28),
					s.Radius(8),
					s.Align(s.Center),
					s.Justify(s.Center),
					s.Cursor(s.CursorPointer),
					s.Hover(s.Background(colHover)),
				).Label(locales.HealthAlert()).Tooltip(summary).OnClick(func() {
					if issue == nil {
						st.revealDevice.Set(st.deviceHealth.Peek().id)
						st.openSettings(settingsDevices)
					} else {
						st.openHealthSettings(issue)
					}
				}).Children(func() {
					ui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.Background(colRose))
				})
			})
		})
	})
}

const compactWidth = 780

func narrowWindow() func() bool {
	size := ui.Current().Size()
	return func() bool { return size.Get().Width < compactWidth }
}

func sidebarWidth(width float32) float32 {
	if width < compactWidth {
		return 56
	}
	if width < 960 {
		return 144
	}
	return 196
}

func renderSidebar(st *appState, off domain.ResourceMask) {
	size := ui.Current().Size()
	narrow := narrowWindow()
	ui.Column().Style(
		s.Dynamic(func() s.Attr { return s.Width(sidebarWidth(size.Get().Width)) }),
		s.NoShrink(true),
		s.Height(s.Fill),
		s.Padding(12, 12, 24, 18),
		s.When(narrow, s.Padding(12, 4, 24, 12)),
		s.Gap(4),
	).Children(func() {
		for _, item := range st.navItems(off) {
			id := item.ID
			ui.Row().Style(
				stSideRow,
				s.When(narrow, s.Padding(0), s.Justify(s.Center)),
				s.When(func() bool { return st.page.Get() == id }, stSideRowActive),
			).Label(item.Label).Tooltip(item.Label + "  " + item.Shortcut).OnClick(func() {
				st.navigate(id)
			}).Children(func() {
				if id == PageOverview {
					navigationLogo()
				} else {
					ui.Icon(item.Icon).Style(s.Width(16), s.Height(16), s.NoShrink(true))
				}
				ui.Show(func() bool { return !narrow() }, func() {
					ui.Text(item.title()).Style(s.FontSize(13), s.NoWrap(true), s.Grow(1))
				})
			})
		}
	})
}

func renderMainCanvas(st *appState) {
	size := ui.Current().Size()
	ui.Box().Style(s.Grow(1), s.MinWidth(0), s.Height(s.Fill)).Children(func() {
		ui.DynamicOn(st.page.Get, func(p string) {
			if p == PageSettings {
				viewSettings(st)
				return
			}
			scroll := ui.ScrollView().Scrollbars(false).Style(s.Width(s.Fill), s.Height(s.Fill))
			st.scroll = scroll
			if st.shoot != nil {
				st.shoot.page = shotPage{scroll: scroll}
			}
			scroll.Children(func() {
				body := ui.Box().Style(s.Width(s.Fill), s.Dynamic(func() s.Attr {
					if size.Get().Width < compactWidth {
						return s.Padding(12, 16, 24, 16)
					}
					if size.Get().Width < 960 && st.sidebarOpen.Get() {
						return s.Padding(16, 20, 32, 20)
					}
					return s.Padding(16, 36, 36, 36)
				}))
				if st.shoot != nil {
					st.shoot.page.body = body
				}
				body.Children(func() {
					switch p {
					case PageSystem:
						ui.DynamicOn(st.disabled, func(off domain.ResourceMask) { viewSystem(st, off) })
					case PageApps:
						viewApps(st)
					case PageKeys:
						viewKeys(st)
					case PageAI:
						viewAI(st)
					default:
						ui.DynamicOn(st.disabled, func(off domain.ResourceMask) { viewOverview(st, off) })
					}
				})
			})
		})
	})
}
