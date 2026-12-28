//go:build !android && !ios

package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"shihen/internal/collector"
	"shihen/internal/domain"
	"shihen/internal/locales"
	"shihen/internal/remote"
	"shihen/internal/service"
	"shihen/internal/storage"
	shihenui "shihen/internal/ui"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/permissionflow"
	"github.com/egoist/mygo/plugins/updater"
	"github.com/egoist/mygo/ui"
)

//go:embed tray.png
var trayIcon []byte

func main() {
	if !mygo.App.IsPackaged() {
		mygo.App.SetName("Shihen")
	}
	if !mygo.App.RequestSingleInstanceLock() {
		return
	}
	mygo.Use(updater.Plugin)

	bgFlag := slices.Contains(os.Args[1:], "--background")

	// MyGo installs its own two-stage signal handler on Unix.
	if runtime.GOOS == "windows" {
		sigCh := make(chan os.Signal, 1)
		signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
		go func() { <-sigCh; signal.Stop(sigCh); mygo.App.Quit() }()
	}

	var (
		mu                  sync.Mutex
		win                 *mygo.Window
		createMain          func() *mygo.Window
		tray                *mygo.Tray
		flyout              *mygo.Window
		flyoutSnap          *ui.Signal[*domain.Snapshot]
		devices             *remote.Monitor
		traySelection       *ui.Signal[shihenui.TrayConfig]
		updateTrayCfg       func(func(*shihenui.TrayConfig))
		syncVisible         func()
		scheduleReclaim     func()
		reclaimTimer        *time.Timer
		eng                 *service.Engine
		dbPath              string
		lastTrayKey         string
		lastTrayStyle       string
		lastTrayCols        []shihenui.TrayColumn
		lastTrayDark        bool
		lastTrayTip         string
		lastSnap            *domain.Snapshot
		trayCfg             = shihenui.DefaultTrayConfig()
		trayCfgPath         string
		prefsPath           string
		prefs               appPrefs
		prefsLoaded         bool
		bootDone            = make(chan struct{})
		bootCtx, cancelBoot = context.WithCancel(context.Background())
	)

	dashSig := ui.NewSignalFunc[domain.Dashboard](nil, nil)

	navSig := ui.NewSignal(shihenui.Destination{})
	errSig := ui.NewSignal("")

	// UI changes and background snapshots share the same atomic preferences file.
	savePrefsLocked := func() {
		if prefsPath != "" {
			if err := saveAppPrefs(prefsPath, prefs); err != nil {
				log.Printf("save preferences: %v", err)
			}
		}
	}

	updatePrefs := func(fn func(*appPrefs)) {
		mu.Lock()
		defer mu.Unlock()
		fn(&prefs)
		savePrefsLocked()
	}

	showMain := func() {
		mu.Lock()
		w := win
		fl := flyout
		mu.Unlock()
		if fl != nil {
			fl.Close()
		}
		if w == nil && createMain != nil {
			w = createMain()
		}
		if w != nil {
			w.Show()
			w.Focus()
		}
		mygo.App.Focus()
	}

	navigateMain := func(target shihenui.Destination) {
		showMain()
		mu.Lock()
		w := win
		mu.Unlock()
		if w != nil {
			w.Update(func() {
				navSig.Set(target)
			})
		}
	}

	screenshot := func(target **mygo.Window) *shihenui.ScreenshotHost {
		return &shihenui.ScreenshotHost{
			Capture: func() ([]byte, error) {
				mu.Lock()
				w := *target
				mu.Unlock()
				if w == nil {
					return nil, errors.New("window closed")
				}
				return w.CapturePage()
			},
			Preferences: func() shihenui.ScreenshotPrefs {
				mu.Lock()
				defer mu.Unlock()
				return prefs.Screenshot
			},
			SetPreferences: func(next shihenui.ScreenshotPrefs) {
				updatePrefs(func(p *appPrefs) { p.Screenshot = next })
			},
			Output: outputScreenshot,
		}
	}

	refreshQuotas := func(agent string) {
		mu.Lock()
		engine := eng
		mu.Unlock()
		if engine != nil {
			go engine.RefreshQuotas(bootCtx, agent)
		}
	}

	toggleFlyout := func() {
		mu.Lock()
		fl := flyout
		tr := tray
		snap, cfg := lastSnap, trayCfg
		refresh := prefs.HistorySettings.Refresh
		off := prefs.disabled()
		mu.Unlock()
		if fl != nil {
			fl.Close()
			return
		}
		if tr == nil {
			showMain()
			return
		}
		panelSnap := ui.NewSignalFunc[*domain.Snapshot](snap, nil)
		const panelWidth = 348
		onResize := prepareTrayFlyout(panelWidth)
		content := shihenui.DeviceFlyout(panelSnap, off, cfg, showMain, navigateMain, mygo.App.Quit, screenshot(&flyout), shihenui.FlyoutActions{Devices: devices, Refresh: refresh, UpdateTray: updateTrayCfg, RefreshQuotas: refreshQuotas})
		panel := mygo.NewFlyout(mygo.FlyoutOptions{
			Tray:       tr,
			Placement:  mygo.PlacementBottom,
			Gap:        4,
			Width:      panelWidth,
			Height:     460,
			FitContent: true,
			MinWidth:   panelWidth,
			MaxWidth:   panelWidth,
			MinHeight:  140,
			Focusable:  true,
			Shadow:     true,
			Popover:    true,
			Content:    ui.View(content),
		})
		mu.Lock()
		flyout = panel
		flyoutSnap = panelSnap
		sv := syncVisible
		mu.Unlock()
		if sv != nil {
			sv()
		}
		if onResize != nil {
			panel.OnResize(onResize)
		}
		if runtime.GOOS == "linux" {
			// GTK can report focus loss inside gtk_window_destroy. MyGo
			// dismisses a focused tray flyout again in that callback.
			closing := false
			panel.OnClose(func(e *mygo.CloseEvent) {
				if closing {
					e.PreventDefault()
				}
				closing = true
			})
		}
		panel.OnClosed(func() {
			mu.Lock()
			if flyout == panel {
				flyout = nil
				flyoutSnap = nil
			}
			sv, sr := syncVisible, scheduleReclaim
			mu.Unlock()
			if sv != nil {
				sv()
			}
			if sr != nil {
				sr()
			}
		})
	}

	// Keep running quietly in the menu bar when the main window is hidden or flyout closes.
	mygo.App.OnWindowAllClosed(func() {})

	mygo.App.OnActivate(func(hasVisibleWindows bool) {
		if !hasVisibleWindows {
			showMain()
		}
	})

	mygo.App.OnSecondInstance(func(_ []string, _ string) {
		showMain()
	})

	var quickKey ui.KeyShortcut
	bindQuickView := func(next ui.KeyShortcut) error {
		if next == quickKey {
			return nil
		}
		// Register before releasing the old binding so conflicts are non-destructive.
		if !next.IsZero() {
			if err := mygo.GlobalShortcut.Register(next.Accelerator(), toggleFlyout); err != nil {
				return err
			}
		}
		if !quickKey.IsZero() {
			mygo.GlobalShortcut.Unregister(quickKey.Accelerator())
		}
		quickKey = next
		return nil
	}

	mygo.App.WhenReady(func() {
		loginSupported := mygo.App.IsPackaged() && !mygo.IsDev()
		if loginSupported {
			if err := migrateLoginItem(); err != nil {
				log.Printf("migrate login item: %v", err)
			}
		}
		if base, err := mygo.App.Path(mygo.PathUserData); err == nil {
			dir := filepath.Join(base, "telemetry")
			trayCfgPath = filepath.Join(dir, "tray.json")
			trayCfg = shihenui.LoadTrayConfig(trayCfgPath)
			prefsPath = filepath.Join(dir, "prefs.json")
			prefs = loadAppPrefs(prefsPath)
			dbPath = filepath.Join(dir, "shihen.db")
		}
		if dbPath != "" {
			devices = remote.New(bootCtx, filepath.Join(filepath.Dir(dbPath), "devices.json"), deviceVault{mygo.Secrets}, func() (domain.SystemPoint, domain.ResourceMask) {
				mu.Lock()
				defer mu.Unlock()
				if lastSnap == nil || len(lastSnap.Recent) == 0 {
					return domain.SystemPoint{}, domain.SystemMetrics
				}
				return lastSnap.Recent[len(lastSnap.Recent)-1], prefs.disabled()
			})
			devices.SetTemperatureReader(collector.Temperatures)
			go func() { devices.SetInfo(remote.DesktopInfo(bootCtx)) }()
			var asleep bool
			locked := lockedAtLaunch()
			devices.Pause(locked)
			powerChange := func(flag *bool, value bool) func() {
				return func() {
					mu.Lock()
					*flag = value
					devices.Pause(asleep || locked)
					mu.Unlock()
				}
			}
			mygo.Power.OnLockScreen(powerChange(&locked, true))
			mygo.Power.OnUnlockScreen(powerChange(&locked, false))
			mygo.Power.OnSuspend(powerChange(&asleep, true))
			mygo.Power.OnResume(powerChange(&asleep, false))
		}
		traySelection = ui.NewSignalFunc(trayCfg, nil)
		appName := mygo.App.Name()
		updates := updateHost()

		trayOpts := mygo.TrayOptions{ID: "main", MonospacedTitle: true, ToolTip: appName}
		if runtime.GOOS != "darwin" {
			trayOpts.Icon = trayIcon
		}
		var makeMenu func() *mygo.Menu

		tr, err := mygo.NewTray(trayOpts)
		setTheme := desktopTheme(bootCtx, prefs.effectiveTheme(), tr)
		if err != nil {
			fmt.Fprintf(os.Stderr, "shihen: tray unavailable: %v\n", err)
		} else {
			mu.Lock()
			tray = tr
			mu.Unlock()

			key, keyErr := ui.ParseKeyShortcut(prefs.QuickViewKey)
			if keyErr == nil {
				keyErr = bindQuickView(key)
			}
			if keyErr != nil {
				log.Printf("quick view shortcut: %v", keyErr)
			}
			makeMenu = func() *mygo.Menu {
				mu.Lock()
				hideSystem := devices == nil && prefs.disabled()&domain.SystemMetrics == domain.SystemMetrics
				mu.Unlock()
				quick := locales.QuickView()
				if !quickKey.IsZero() {
					quick += "    " + quickKey.String()
				}
				check := updater.MenuItem()
				check.Hidden = updates == nil
				return mygo.NewMenu([]*mygo.MenuItem{
					{Label: locales.OpenWindow(), Click: func(*mygo.MenuItem, *mygo.Window) { showMain() }},
					{Label: quick, Click: func(*mygo.MenuItem, *mygo.Window) { toggleFlyout() }},
					mygo.Separator(),
					{Label: locales.SystemMonitor(), Hidden: hideSystem, Click: func(*mygo.MenuItem, *mygo.Window) { navigateMain(shihenui.Destination{Page: shihenui.PageSystem}) }},
					{Label: locales.MenuSettings(), Click: func(*mygo.MenuItem, *mygo.Window) { navigateMain(shihenui.Destination{Page: shihenui.PageSettings}) }},
					check,
					mygo.Separator(),
					{Label: locales.QuitApp(appName), Click: func(*mygo.MenuItem, *mygo.Window) { mygo.App.Quit() }},
				})
			}
			if runtime.GOOS == "linux" {
				tr.SetMenu(makeMenu())
				mygo.App.OnLocaleChanged(func(string) { tr.SetMenu(makeMenu()) })
				tr.OnClick(toggleFlyout)
			} else {
				tr.OnClick(toggleFlyout)
				tr.OnRightClick(func() {
					mu.Lock()
					fl := flyout
					mu.Unlock()
					if fl != nil {
						fl.Close()
					}
					tr.SetMenu(makeMenu())
					defer tr.SetMenu(nil)
					tr.PopUpMenu()
				})
			}
		}

		applyTray := func(snap *domain.Snapshot, cfg shihenui.TrayConfig) {
			if tr == nil {
				return
			}
			mu.Lock()
			off := prefs.disabled()
			mu.Unlock()
			cfg = cfg.Visible(off)
			snap = cfg.TrayFrame(snap, devices, off)
			if runtime.GOOS != "darwin" {
				// Keep the icon: Windows has no tray title and some Linux panels ignore it.
				title, tip := shihenui.DesktopTrayText(appName, snap, cfg)
				mu.Lock()
				tipChanged, titleChanged := tip != lastTrayTip, title != lastTrayKey
				lastTrayTip, lastTrayKey = tip, title
				mu.Unlock()
				if tipChanged {
					tr.SetToolTip(tip)
				}
				if runtime.GOOS == "linux" && titleChanged {
					tr.SetTitle(title)
				}
				return
			}
			// Replacing a native tooltip dismisses it. Keep the displayed reading
			// until the pointer leaves, without pausing the menu bar metrics.
			b, p := tr.Bounds(), mygo.Screen.CursorScreenPoint()
			hovered := p.X >= b.X && p.X < b.X+b.Width && p.Y >= b.Y && p.Y < b.Y+b.Height
			tip := shihenui.TrayTooltip(appName, snap, off, cfg)
			if snap == nil {
				// Show the selected metrics with placeholders until the first sample.
				snap = &domain.Snapshot{}
			}
			dark := tr.Dark()
			cols := shihenui.BuildTrayColumns(snap, cfg)
			mu.Lock()
			if hovered && lastTrayTip != "" {
				tip = lastTrayTip
			}
			tipChanged := tip != lastTrayTip
			iconChanged := cfg.Style != lastTrayStyle || dark != lastTrayDark || !slices.Equal(cols, lastTrayCols)
			lastTrayStyle, lastTrayDark, lastTrayCols = cfg.Style, dark, cols
			lastTrayTip = tip
			mu.Unlock()
			if tipChanged {
				tr.SetToolTip(tip)
				tr.SetAccessibilityLabel(tip)
			}
			if !iconChanged {
				return
			}

			if len(cols) == 0 {
				_ = tr.SetIconSize(trayIcon, true, 16, 16)
				tr.SetTitle("")
				return
			}
			if pngData, w, h, ok := shihenui.RenderTray(cols, cfg.Style, dark); ok {
				_ = tr.SetIconSize(pngData, false, w, h)
				tr.SetTitle("")
				return
			}
			title := shihenui.FormatTrayTitleWithConfig(snap, cfg)
			if title == "" {
				_ = tr.SetIconSize(trayIcon, true, 16, 16)
				tr.SetTitle("")
				return
			}
			_ = tr.SetIconSize(nil, true, 16, 16)
			tr.SetTitle(title)
		}

		if runtime.GOOS == "darwin" && tr != nil {
			tr.OnAppearanceChange(func() {
				mu.Lock()
				snap, cfg := lastSnap, trayCfg
				mu.Unlock()
				applyTray(snap, cfg)
			})
		}
		applyTray(nil, trayCfg)

		// The fanout runs off the main thread. Render from the latest state
		// when dispatched, so a queued stacked icon cannot overwrite a new style.
		trayPending := false
		closeAgentNotice := make(map[string]func())
		onSnapshot := func(snap *domain.Snapshot) {
			mu.Lock()
			previous, ai := lastSnap, prefs.AISettings
			lastSnap = snap
			schedule := !trayPending
			trayPending = true
			saveP := false
			if prefsLoaded && prefsPath != "" {
				if !slices.Equal(prefs.SeenAgentStorage, snap.Agents.SeenStorage) {
					prefs.SeenAgentStorage = slices.Clone(snap.Agents.SeenStorage)
					saveP = true
				}
				if snap.IdleMinutes > 0 && snap.IdleMinutes != prefs.effectiveIdleMinutes() {
					prefs.IdleMinutes = snap.IdleMinutes
					saveP = true
				}
				if snap.IdleMinutes > 0 && snap.RetentionDays != prefs.effectiveRetentionDays() {
					d := snap.RetentionDays
					prefs.RetentionDays = &d
					saveP = true
				}
			}
			if saveP {
				savePrefsLocked()
			}
			fl, panelSnap := flyout, flyoutSnap
			mu.Unlock()
			if previous != nil {
				for _, old := range previous.Agents.Alerts {
					if old.Seen || slices.ContainsFunc(snap.Agents.Alerts, func(a domain.AgentAlert) bool { return !a.Seen && old.SameEvent(a) }) {
						continue
					}
					id := "agent:" + old.Agent + ":" + old.Kind
					if closeNotice := closeAgentNotice[id]; closeNotice != nil {
						closeNotice()
						delete(closeAgentNotice, id)
					} else if old.Resumed {
						mygo.NewNotification(mygo.NotificationOptions{ID: id}).Close()
					}
				}
			}
			for _, alert := range snap.Agents.Alerts {
				if alert.Seen || alert.Resumed || ai.Disabled || !ai.Selected(alert.Agent) || !ai.Limits(alert.Agent).Notify || previous != nil && slices.ContainsFunc(previous.Agents.Alerts, alert.SameEvent) {
					continue
				}
				title, body := shihenui.AgentNotification(alert)
				id := "agent:" + alert.Agent + ":" + alert.Kind
				noteCtx, cancel := context.WithCancel(bootCtx)
				n := mygo.NewNotification(mygo.NotificationOptions{Title: title, Body: body, ID: id})
				closeAgentNotice[id] = func() { cancel(); n.Close() }
				go func() {
					if err := n.ShowContext(noteCtx); err != nil && noteCtx.Err() == nil {
						log.Printf("agent notification: %v", err)
					}
				}()
			}
			if schedule {
				mygo.App.WhenReady(func() {
					mu.Lock()
					trayPending = false
					latest, cfg := lastSnap, trayCfg
					mu.Unlock()
					if bootCtx.Err() == nil {
						applyTray(latest, cfg)
					}
				})
			}
			if fl != nil {
				fl.Update(func() {
					panelSnap.Set(snap)
				})
			}
		}

		onTrayChange := func(cfg shihenui.TrayConfig) {
			mu.Lock()
			trayCfg = cfg
			snap := lastSnap
			path := trayCfgPath
			mu.Unlock()
			if path != "" {
				_ = shihenui.SaveTrayConfig(path, cfg)
			}
			syncVisible()
			applyTray(snap, cfg)
		}

		updateTrayCfg = func(edit func(*shihenui.TrayConfig)) {
			mu.Lock()
			next, w := trayCfg, win
			mu.Unlock()
			edit(&next)
			onTrayChange(next)
			if w != nil {
				w.Update(func() { traySelection.Set(next) })
			} else {
				traySelection.Set(next)
			}
		}

		refreshMonitors := func() {
			mu.Lock()
			snap, cfg, fl := lastSnap, trayCfg, flyout
			mu.Unlock()
			if fl != nil {
				fl.Close()
			}
			syncVisible()
			if runtime.GOOS == "linux" && tr != nil {
				tr.SetMenu(makeMenu())
			}
			applyTray(snap, cfg)
		}
		desktop := collector.New(prefs.HistorySettings)
		onRemoteLoad := func(ctx context.Context, notice remote.LoadNotice) {
			title, body := shihenui.RemoteNotification(notice)
			kind := "cpu"
			if notice.Metric == domain.Memory {
				kind = "memory"
			}
			n := mygo.NewNotification(mygo.NotificationOptions{ID: "device:" + notice.Device.ID + ":" + kind, Title: title, Body: body})
			if err := n.ShowContext(ctx); err != nil {
				if ctx.Err() == nil {
					log.Printf("device notification: %v", err)
				}
				return
			}
			context.AfterFunc(ctx, func() {
				if bootCtx.Err() == nil {
					n.Close()
				}
			})
		}
		syncVisible = func() {
			mu.Lock()
			mainOpen, panelOpen := win != nil, flyout != nil
			engine, cfg, off := eng, trayCfg, prefs.disabled()
			needProcesses := off&domain.AIMonitor == 0 && len(prefs.AISettings.EnabledAgents) > 0
			if (mainOpen || panelOpen) && reclaimTimer != nil {
				reclaimTimer.Stop()
				reclaimTimer = nil
			}
			mu.Unlock()
			var peers []remote.Device
			if !mainOpen && panelOpen && !cfg.HideDevices && devices != nil {
				peers = devices.Devices()
			}
			live := cfg.LiveMetrics(panelOpen, peers)
			if mainOpen {
				live = domain.SystemMetrics | domain.ActivityMonitor
			} else if devices != nil && devices.Link() != "" {
				live |= domain.SystemMetrics
			}
			if needProcesses {
				live |= domain.CPU | domain.Memory | domain.ActivityMonitor
			}
			desktop.SetDemand(live, mainOpen || panelOpen && !cfg.HideRanking)
			if engine != nil {
				engine.SetView(mainOpen, panelOpen, cfg.TrayQuery(panelOpen, off))
			}
		}
		if devices != nil {
			devices.SetLoadHandler(prefs.HistorySettings.Refresh, onRemoteLoad)
			devices.SetUsageReader(func(ctx context.Context) (remote.Usage, error) {
				desktop.RequestUsage()
				tick := time.NewTicker(125 * time.Millisecond)
				defer tick.Stop()
				for {
					mu.Lock()
					snap, off, refresh := lastSnap, prefs.disabled(), prefs.HistorySettings.Refresh
					mu.Unlock()
					if off&domain.ActivityMonitor != 0 || off&(domain.CPU|domain.Memory) == domain.CPU|domain.Memory {
						return remote.Usage{}, remote.ErrUsageUnavailable
					}
					if snap != nil && len(snap.LiveApps) > 0 && time.Since(time.UnixMilli(snap.LiveAppsMS)).Abs() <= refresh.Duration()+time.Second/2 && (off&domain.CPU != 0 || snap.LiveIntervalMS > 0) {
						return remote.UsageFromSnapshot(snap, off), nil
					}
					select {
					case <-ctx.Done():
						return remote.Usage{}, ctx.Err()
					case <-tick.C:
					}
				}
			})
		}
		scheduleReclaim = func() {
			mu.Lock()
			if reclaimTimer != nil {
				reclaimTimer.Stop()
			}
			reclaimTimer = time.AfterFunc(2*time.Second, func() {
				mu.Lock()
				hidden := win == nil && flyout == nil
				mu.Unlock()
				if hidden {
					debug.FreeOSMemory()
					releaseNativeMemory()
				}
			})
			mu.Unlock()
		}
		sources := desktop.Sources()
		var agents []string
		for _, src := range sources {
			if agent, ok := strings.CutPrefix(src.ID(), "ai:"); ok {
				agents = append(agents, agent)
			}
		}
		accounts := service.NewAccounts()
		backups := new(service.Backups)
		host := shihenui.HostActions{
			Updates:        updates,
			Devices:        devices,
			TraySelection:  traySelection,
			DeviceRevision: ui.NewSignal(0),
			CopyLink:       mygo.Clipboard.WriteText,
			Backups: backupHost(backups, func() *mygo.Window {
				mu.Lock()
				defer mu.Unlock()
				return win
			}, func(dir string) error {
				mu.Lock()
				defer mu.Unlock()
				next := prefs
				next.BackupDir = dir
				if err := saveAppPrefs(prefsPath, next); err != nil {
					return err
				}
				prefs = next
				return nil
			}),
			Screenshot: screenshot(&win),
			Accounts:   accounts,
			QuickViewShortcut: func() (ui.KeyShortcut, bool) {
				mu.Lock()
				saved := prefs.QuickViewKey
				mu.Unlock()
				k, err := ui.ParseKeyShortcut(saved)
				return k, err == nil && k == quickKey
			},
			SetQuickViewShortcut: func(next ui.KeyShortcut) error {
				if tr == nil {
					return errors.New("tray unavailable")
				}
				if err := bindQuickView(next); err != nil {
					return err
				}
				updatePrefs(func(p *appPrefs) { p.QuickViewKey = next.Accelerator() })
				if runtime.GOOS == "linux" {
					tr.SetMenu(makeMenu())
				}
				return nil
			},
			HistorySettings: prefs.HistorySettings,
			IdleMinutes:     prefs.effectiveIdleMinutes(),
			RetentionDays:   prefs.RetentionDays,
			KeyboardEnabled: prefs.KeyboardEnabled,
			SetKeyboard: func(enabled bool) {
				updatePrefs(func(p *appPrefs) {
					p.KeyboardEnabled = enabled
					if eng != nil {
						eng.SetKeyboard(enabled)
					}
				})
				refreshMonitors()
			},
			SetHistory: func(settings domain.HistorySettings) {
				updatePrefs(func(p *appPrefs) {
					p.HistorySettings = settings
					desktop.SetMonitoring(settings)
					if devices != nil {
						devices.SetLoadHandler(settings.Refresh, onRemoteLoad)
					}
					if eng != nil {
						eng.SetHistory(settings)
					}
				})
				refreshMonitors()
			},
			MarkAgentAlertsSeen: func(alerts []domain.AgentAlert) {
				mu.Lock()
				engine := eng
				mu.Unlock()
				if engine != nil {
					go engine.MarkAgentAlertsSeen(bootCtx, alerts)
				}
			},
			RefreshQuotas: refreshQuotas,
			RefreshAgentSpace: func() {
				mu.Lock()
				defer mu.Unlock()
				if eng != nil {
					eng.RefreshAgentSpace()
				}
			},
			AIAgents:   agents,
			AISettings: prefs.AISettings,
			SetAI: func(settings domain.AISettings) {
				updatePrefs(func(p *appPrefs) {
					p.AISettings = settings
					if eng != nil {
						eng.SetAI(settings)
					}
				})
				refreshMonitors()
			},
			ChosenLocale: mygo.App.ChosenLocale,
			SetLocale:    mygo.App.SetLocale,
			Theme:        prefs.effectiveTheme(),
			SetTheme: func(mode string) {
				setTheme(mode)
				updatePrefs(func(p *appPrefs) { p.Theme = mode })
			},
			AutostartSupported: loginSupported,
			Autostart:          loginSupported && mygo.App.OpenAtLogin(),
			SetAutostart:       mygo.App.SetOpenAtLogin,
			StartHidden:        prefs.StartHidden,
			SetStartHidden: func(on bool) {
				updatePrefs(func(p *appPrefs) { p.StartHidden = on })
			},
			SeparateRanges:    prefs.SeparateRanges,
			SetSeparateRanges: func(on bool) { updatePrefs(func(p *appPrefs) { p.SeparateRanges = on }) },
			SidebarOpen:       prefs.SidebarOpen,
			SetSidebarOpen: func(on bool) {
				updatePrefs(func(p *appPrefs) { p.SidebarOpen = on })
			},
			RequestPermission: func(kind string) {
				go requestPermission(bootCtx, kind)
			},
			OpenPermission: func(kind string) {
				go guidePermission(bootCtx, kind)
			},
			Temperatures: collector.Temperatures,
			PickDiskFolder: func() (string, error) {
				mu.Lock()
				parent := win
				mu.Unlock()
				paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: parent, Directory: true, Title: locales.DriveChoose()})
				if errors.Is(err, mygo.ErrCanceled) || (err == nil && len(paths) == 0) {
					return "", nil
				}
				if err != nil {
					return "", err
				}
				return paths[0], nil
			},
			RevealDiskItem: mygo.Shell.ShowItemInFolder,
			FileIcon:       mygo.Shell.FileIcon,
			ShowDBInFolder: func() {
				mu.Lock()
				p := dbPath
				mu.Unlock()
				if p != "" {
					mygo.Shell.ShowItemInFolder(p)
				}
			},
			ExportData: func(format string, winRange domain.Window) (string, error) {
				mu.Lock()
				engine := eng
				w := win
				mu.Unlock()
				if engine == nil {
					return "", errors.New(locales.EngineNotReady())
				}
				ext := strings.ToLower(strings.TrimSpace(format))
				if ext != "csv" {
					ext = "json"
				}
				filterName := locales.JsonData()
				if ext == "csv" {
					filterName = locales.CsvTable()
				}
				savePath, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
					Parent:      w,
					Title:       locales.ExportData(),
					DefaultPath: fmt.Sprintf("shihen-%s.%s", time.Now().Format("2006-01-02"), ext),
					Filters:     []mygo.FileFilter{{Name: filterName, Extensions: []string{ext}}},
				})
				if err != nil {
					if errors.Is(err, mygo.ErrCanceled) {
						return "", nil
					}
					return "", err
				}
				if savePath == "" {
					return "", nil
				}
				ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
				defer cancel()
				if err := engine.Export(ctx, winRange, ext, savePath); err != nil {
					return "", err
				}
				return savePath, nil
			},
			NavSignal: navSig,
		}

		startHidden := (bgFlag || prefs.StartHidden) && tr != nil

		// Keep navigation and preferences, but release the native surface and
		// its rendering buffers when only the menu bar is in use.
		mainSnap := ui.NewSignalFunc[*domain.Snapshot](nil, nil)
		view := shihenui.Boot(dashSig, mainSnap, errSig, trayCfg, nil, onTrayChange, host)
		createMain = func() *mygo.Window {
			mu.Lock()
			latest := lastSnap
			mu.Unlock()
			mainSnap.Set(latest)
			w := mygo.NewWindow(mygo.WindowOptions{
				Title:          appName,
				Width:          960,
				Height:         680,
				MinWidth:       560,
				MinHeight:      540,
				TitleBarStyle:  mygo.TitleBarHiddenInset,
				TitleBarHeight: 52,
				StateKey:       "main-v4",
				Content:        ui.View(view),
			})
			w.OnClosed(func() {
				mainSnap.Set(nil)
				mu.Lock()
				win = nil
				mu.Unlock()
				syncVisible()
				scheduleReclaim()
			})
			mu.Lock()
			win = w
			mu.Unlock()
			syncVisible()
			return w
		}
		if !startHidden {
			createMain()
		} else {
			syncVisible()
		}

		updateMain := func(fn func()) {
			mygo.App.WhenReady(func() {
				mu.Lock()
				w := win
				mu.Unlock()
				if w == nil {
					fn()
					return
				}
				w.Update(fn)
			})
		}

		if devices != nil {
			go func() {
				for {
					select {
					case <-bootCtx.Done():
						return
					case <-devices.Changes():
						mygo.App.WhenReady(func() {
							if bootCtx.Err() != nil {
								return
							}
							mu.Lock()
							w, fl, panel, snap, cfg := win, flyout, flyoutSnap, lastSnap, trayCfg
							mu.Unlock()
							syncVisible()
							if cfg.TrayTemperatures {
								applyTray(snap, cfg)
							}
							if w != nil {
								w.Update(func() { host.DeviceRevision.Set(host.DeviceRevision.Peek() + 1) })
							}
							if fl != nil {
								fl.Update(func() { panel.Set(snap) })
							}
						})
					}
				}
			}()
		}

		// Open SQLite, run migrations, and start collectors off the UI thread.
		go func() {
			defer close(bootDone)
			base, err := mygo.App.Path(mygo.PathUserData)
			if err != nil {
				updateMain(func() { errSig.Set(locales.UserDataError()) })
				return
			}
			dir := filepath.Join(base, "telemetry")
			if err := os.MkdirAll(dir, 0o700); err != nil {
				updateMain(func() { errSig.Set(locales.CreateFolderError()) })
				return
			}
			localDB := filepath.Join(dir, "shihen.db")
			mu.Lock()
			dbPath = localDB
			p := prefs
			mu.Unlock()

			store, err := storage.OpenWithBackups(bootCtx, localDB, p.BackupDir)
			if err != nil {
				if bootCtx.Err() != nil {
					return
				}
				updateMain(func() { errSig.Set(fmt.Sprintf(locales.OpenDatabaseError(), err)) })
				return
			}
			if bootCtx.Err() != nil {
				_ = store.Close()
				return
			}

			engine := service.New(store, sources)
			engine.AttachAccounts(accounts, store)
			engine.AttachBackups(backups, store)
			// Apply persisted idle & retention settings before Start so initial prune honors user config.
			engine.SetHistory(p.HistorySettings)
			engine.SetKeyboard(p.KeyboardEnabled)
			engine.MeasureAgents = collector.MeasureAgents
			engine.InitialSeenStorage = p.SeenAgentStorage
			engine.SetAI(p.AISettings)
			engine.SetIdleMinutes(p.effectiveIdleMinutes())
			engine.SetRetentionDays(p.effectiveRetentionDays())
			mu.Lock()
			engine.SetView(win != nil, flyout != nil, trayCfg.TrayQuery(flyout != nil, prefs.disabled()))
			mu.Unlock()
			if err := engine.Start(bootCtx); err != nil {
				_ = engine.Shutdown(context.Background())
				if bootCtx.Err() != nil {
					return
				}
				updateMain(func() { errSig.Set(fmt.Sprintf(locales.StartEngineError(), err)) })
				return
			}

			mu.Lock()
			eng = engine
			prefsLoaded = true
			mu.Unlock()
			// Fan out snapshots independently of the main window so tray & flyout keep updating even when hidden.
			fanout := newFanoutDashboard(engine, onSnapshot)
			updateMain(func() {
				syncVisible()
				dashSig.Set(fanout)
				if startHidden {
					// A tray-only launch has no first window to confirm the update.
					mygo.Updater.ConfirmStart()
					scheduleReclaim()
				}
			})
		}()
	})

	// A notification may launch the app before the tray and window exist.
	mygo.App.OnNotificationClick(func(id string) {
		mygo.App.WhenReady(func() {
			if strings.HasPrefix(id, "device:") || strings.HasPrefix(id, "agent:") {
				mygo.NewNotification(mygo.NotificationOptions{ID: id}).Close()
			}
			if raw, ok := strings.CutPrefix(id, "device:"); ok && devices != nil {
				device, kind, _ := strings.Cut(raw, ":")
				if !slices.ContainsFunc(devices.Devices(), func(d remote.Device) bool { return d.ID == device && !d.Paused }) {
					return
				}
				metric := domain.CPU
				if kind == "memory" {
					metric = domain.Memory
				}
				navigateMain(shihenui.Destination{Page: shihenui.PageSystem, DeviceID: device, DeviceUsage: true, Metric: metric})
				return
			}
			if strings.HasPrefix(id, "agent:") {
				navigateMain(shihenui.Destination{Page: shihenui.PageAI, AgentAlerts: true})
			}
		})
	})

	mygo.App.OnWillQuit(func(*mygo.QuitEvent) {
		if !quickKey.IsZero() {
			mygo.GlobalShortcut.Unregister(quickKey.Accelerator())
		}
		mu.Lock()
		tr := tray
		fl := flyout
		mu.Unlock()
		if fl != nil {
			fl.Close()
		}
		if tr != nil {
			tr.Destroy()
		}
	})

	mygo.App.OnQuit(func() {
		cancelBoot()
		select {
		case <-bootDone:
		case <-time.After(1 * time.Second):
		}

		mu.Lock()
		engine := eng
		dev := devices
		mu.Unlock()
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if dev != nil {
			dev.Wait(ctx)
		}
		if engine == nil {
			return
		}
		if err := engine.Shutdown(ctx); err != nil {
			fmt.Fprintf(os.Stderr, "shihen: shutdown incomplete: %v\n", err)
		}
	})

	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

func updateHost() *shihenui.UpdateHost {
	if !mygo.Updater.Enabled() {
		return nil
	}
	host := &shihenui.UpdateHost{
		Version:               mygo.App.Version(),
		Check:                 updater.CheckForUpdates,
		AutomaticChecks:       ui.NewSignal(updater.AutomaticChecks()),
		AutomaticDownloads:    ui.NewSignal(updater.AutomaticDownloads()),
		SetAutomaticChecks:    updater.SetAutomaticChecks,
		SetAutomaticDownloads: updater.SetAutomaticDownloads,
	}
	// The update window can change these preferences while Settings is open.
	updater.OnChange(func() {
		host.AutomaticChecks.Set(updater.AutomaticChecks())
		host.AutomaticDownloads.Set(updater.AutomaticDownloads())
	})
	return host
}

type fanoutDashboard struct {
	domain.Dashboard
	uiCh chan *domain.Snapshot
}

func newFanoutDashboard(inner domain.Dashboard, onSnap func(*domain.Snapshot)) *fanoutDashboard {
	f := &fanoutDashboard{
		Dashboard: inner,
		uiCh:      make(chan *domain.Snapshot, 1),
	}
	src := inner.Updates()
	go func() {
		defer close(f.uiCh)
		for snap := range src {
			if onSnap != nil {
				onSnap(snap)
			}
			select {
			case <-f.uiCh:
			default:
			}
			f.uiCh <- snap
		}
	}()
	return f
}

func (f *fanoutDashboard) Updates() <-chan *domain.Snapshot { return f.uiCh }

func applyThemeSource(mode string) {
	switch mode {
	case shihenui.ThemeModeLight:
		mygo.Theme.SetSource(mygo.ThemeLight)
	case shihenui.ThemeModeDark:
		mygo.Theme.SetSource(mygo.ThemeDark)
	default:
		mygo.Theme.SetSource(mygo.ThemeSystem)
	}
}

func systemPermission(kind string) permissionflow.Permission {
	if runtime.GOOS == "darwin" && kind == shihenui.PermInputMonitoring {
		return permissionflow.InputMonitoring
	}
	return ""
}

// macOS can return before its prompt is dismissed. Only an explicit
// Settings action should start the separate drag-and-drop guide.
func requestPermission(ctx context.Context, kind string) {
	p := systemPermission(kind)
	if p == "" {
		return
	}
	if _, err := permissionflow.Request(ctx, p); err != nil && ctx.Err() == nil {
		log.Printf("request %s: %v", p, err)
	}
}

func guidePermission(ctx context.Context, kind string) {
	p := systemPermission(kind)
	if p == "" {
		return
	}
	status, err := permissionflow.Check(p)
	if err != nil {
		log.Printf("check %s: %v", p, err)
		return
	}
	if status == permissionflow.Granted {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	if _, err := permissionflow.Guide(ctx, p, permissionflow.GuideOptions{}); err != nil && ctx.Err() == nil {
		log.Printf("guide %s: %v", p, err)
	}
}

type appPrefs struct {
	BackupDir        string                   `json:"backup_dir,omitempty"`
	Screenshot       shihenui.ScreenshotPrefs `json:"screenshot,omitzero"`
	QuickViewKey     string                   `json:"quick_view_key,omitempty"`
	HistorySettings  domain.HistorySettings   `json:"history,omitzero"`
	AISettings       domain.AISettings        `json:"ai,omitzero"`
	SeenAgentStorage []string                 `json:"seen_agent_storage,omitempty"`
	Theme            string                   `json:"theme,omitempty"`
	SidebarOpen      bool                     `json:"sidebar_open"`
	SeparateRanges   bool                     `json:"separate_ranges,omitempty"`
	StartHidden      bool                     `json:"start_hidden"`
	KeyboardEnabled  bool                     `json:"keyboard_enabled"`
	IdleMinutes      int                      `json:"idle_minutes,omitempty"`
	RetentionDays    *int                     `json:"retention_days,omitempty"`
}

func (p appPrefs) disabled() domain.ResourceMask {
	return p.HistorySettings.Disabled(p.KeyboardEnabled, !p.AISettings.Disabled)
}

func (p appPrefs) effectiveTheme() string {
	switch p.Theme {
	case shihenui.ThemeModeLight, shihenui.ThemeModeDark, shihenui.ThemeModeSystem:
		return p.Theme
	default:
		return shihenui.ThemeModeSystem
	}
}

func (p appPrefs) effectiveIdleMinutes() int {
	if p.IdleMinutes <= 0 {
		return 5
	}
	return p.IdleMinutes
}

func (p appPrefs) effectiveRetentionDays() int {
	if p.RetentionDays == nil {
		return 365
	}
	return *p.RetentionDays
}

func loadAppPrefs(path string) appPrefs {
	b, err := os.ReadFile(path)
	if err != nil {
		return appPrefs{}
	}
	var p appPrefs
	_ = json.Unmarshal(b, &p)
	return p
}

func saveAppPrefs(path string, p appPrefs) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
