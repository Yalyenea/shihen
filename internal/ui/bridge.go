package ui

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"shihen/internal/domain"
	"shihen/internal/locales"
	"shihen/internal/remote"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	PageSystem   = "system"
	PageOverview = "overview"
	PageApps     = "apps"
	PageKeys     = "keys"
	PageAI       = "ai"
	PageSettings = "settings"
)

const (
	SysTabOverview = "overview"
	SysTabCompute  = "compute"
	SysTabMem      = "mem"
	SysTabDisk     = "disk"
	SysTabNet      = "net"
)

const (
	SysModeLive    = "live"
	SysModeHistory = "history"
)

const (
	ThemeModeSystem = "system"
	ThemeModeLight  = "light"
	ThemeModeDark   = "dark"
)

const PermInputMonitoring = "input_monitoring"

type navItem struct {
	ID       string
	Label    string
	Shortcut string
	Icon     *ui.SVG
}

func (st *appState) disabled() domain.ResourceMask {
	return st.recording.Get().Disabled(st.keyboard.Get(), st.aiEnabled.Get())
}

func (st *appState) pageEnabled(page string, off domain.ResourceMask) bool {
	switch page {
	case PageApps:
		return off&domain.ActivityMonitor == 0
	case PageKeys:
		return off&domain.KeyboardMonitor == 0
	case PageAI:
		return off&domain.AIMonitor == 0
	case PageSystem:
		return st.host.Devices != nil || off&domain.SystemMetrics != domain.SystemMetrics
	}
	return true
}

func (st *appState) navItems(off domain.ResourceMask) []navItem {
	items := []navItem{
		{ID: PageOverview, Label: locales.Overview(), Shortcut: ui.ShortcutText(ui.Cmd, ui.Key1)},
		{ID: PageSystem, Label: locales.System(), Shortcut: ui.ShortcutText(ui.Cmd, ui.Key2), Icon: icoSystem},
		{ID: PageApps, Label: locales.Apps(), Shortcut: ui.ShortcutText(ui.Cmd, ui.Key3), Icon: icoApps},
		{ID: PageKeys, Label: locales.Keyboard(), Shortcut: ui.ShortcutText(ui.Cmd, ui.Key4), Icon: icoKeys},
		{ID: PageAI, Label: "AI", Shortcut: ui.ShortcutText(ui.Cmd, ui.Key5), Icon: icoAI},
		{ID: PageSettings, Label: locales.Settings(), Shortcut: ui.ShortcutText(ui.Cmd, ui.Key6), Icon: icoSettings},
	}
	return slices.DeleteFunc(items, func(n navItem) bool { return !st.pageEnabled(n.ID, off) })
}

type UpdateHost struct {
	Version               string
	Check                 func()
	AutomaticChecks       *ui.Signal[bool]
	AutomaticDownloads    *ui.Signal[bool]
	SetAutomaticChecks    func(bool)
	SetAutomaticDownloads func(bool)
}

// HostActions connects the pure UI package to OS/host actions owned by cmd/shihen.
// Zero values are valid for headless tests via Root(dash).
type HostActions struct {
	Updates              *UpdateHost
	Devices              *remote.Monitor
	TraySelection        *ui.Signal[TrayConfig]
	DeviceRevision       *ui.Signal[int]
	CopyLink             func(string)
	Backups              *BackupHost
	Screenshot           *ScreenshotHost
	Accounts             domain.AccountManager
	QuickViewShortcut    func() (ui.KeyShortcut, bool)
	SetQuickViewShortcut func(ui.KeyShortcut) error
	HistorySettings      domain.HistorySettings
	SetHistory           func(domain.HistorySettings)
	IdleMinutes          int
	RetentionDays        *int
	KeyboardEnabled      bool
	SetKeyboard          func(bool)
	AIAgents             []string
	AISettings           domain.AISettings
	SetAI                func(domain.AISettings)
	RefreshAgentSpace    func()
	RefreshQuotas        func(string)
	MarkAgentAlertsSeen  func([]domain.AgentAlert)
	ChosenLocale         func() string
	SetLocale            func(string)
	Theme                string
	SetTheme             func(string)
	AutostartSupported   bool
	Autostart            bool
	SetAutostart         func(bool) error
	StartHidden          bool
	SetStartHidden       func(bool)
	SidebarOpen          bool
	SetSidebarOpen       func(bool)
	SeparateRanges       bool
	SetSeparateRanges    func(bool)
	RequestPermission    func(kind string)
	OpenPermission       func(kind string)
	ShowDBInFolder       func()
	Temperatures         func(domain.ResourceMask) domain.Temperatures
	PickDiskFolder       func() (string, error)
	RevealDiskItem       func(string)
	FileIcon             func(string, int) ([]byte, error)
	ExportData           func(format string, win domain.Window) (string, error)
	NavSignal            *ui.Signal[Destination]
}

// appState owns reactive UI signals for a mounted window.
type appState struct {
	devices         *ui.Signal[*remote.View]
	deviceHealth    *ui.Memo[deviceProblem]
	revealDevice    *ui.Signal[string]
	deviceJump      *ui.Signal[Destination]
	deviceList      *ui.Memo[[]remote.Device]
	addingDevice    bool
	temperatures    *ui.Signal[domain.Temperatures]
	scroll          ui.Element
	ranking         ui.Element
	rankingExpanded *ui.Signal[bool]
	shoot           *screenshots
	revealAccountID string
	*windowState
	historyFrame  *ui.Memo[*domain.Snapshot]
	systemHistory *ui.Memo[*domain.Snapshot]
	activityDays  *ui.Memo[[]domain.ActivityDay]
	accountViews  *ui.Memo[[]domain.AccountView]

	dash  domain.Dashboard
	host  HostActions
	ctx   *ui.Context
	alive atomic.Bool
}

// MyGo rebuilds the native view on a locale change. Keep window preferences,
// navigation and the latest snapshot outside that view's subscription lifetime.
type windowState struct {
	navigation                  *ui.Signal[pageHistory]
	devicePane                  *ui.Signal[string]
	deviceMetric                *ui.Signal[domain.ResourceMask]
	deviceID                    *ui.Signal[string]
	storageBusy                 atomic.Bool
	drive                       driveReading
	recording                   *ui.Signal[domain.HistorySettings]
	aiSettings                  domain.AISettings
	aiEnabled                   *ui.Signal[bool]
	snap                        *ui.Signal[*domain.Snapshot]
	page                        *ui.Signal[string]
	settingsTab                 *ui.Signal[string]
	sysTab                      *ui.Signal[string]
	sysMode                     *ui.Signal[string]
	appFilter                   appFilter
	computeSort                 *ui.Signal[string]
	computeDesc                 *ui.Signal[bool]
	aiAgent                     *ui.Signal[string]
	aiTab, agentMode, agentOpen *ui.Signal[string]
	aiChartMode                 *ui.Signal[string]
	trayCfg                     *ui.Signal[TrayConfig]
	onTrayChange                func(TrayConfig)
	sidebarOpen                 *ui.Signal[bool]
	*rangeState
	pageRanges     map[string]rangeSelection
	exportRange    *rangeState
	activityMetric *ui.Signal[domain.ResourceMask]
	activityApp    *ui.Signal[string]
	activityOpen   map[domain.ResourceMask]*ui.Signal[bool]
	keyboard       *ui.Signal[bool]
	theme          *ui.Signal[string]
	autostart      *ui.Signal[bool]
	startHidden    *ui.Signal[bool]
	idleMinutes    *ui.Signal[int]
	retentionDays  *ui.Signal[int]
	dbStats        *ui.Signal[*domain.DBStats]
	statsFailed    *ui.Signal[bool]
	loginError     *ui.Signal[string]
	settingsNotice *ui.Signal[string]
}

type rangeState struct {
	target        domain.Dashboard
	selectedRange *ui.Signal[domain.Range]
	customFromMS  *ui.Signal[int64]
	customToMS    *ui.Signal[int64]
}

func newRangeState() *rangeState {
	return &rangeState{selectedRange: ui.NewSignal(domain.Today), customFromMS: ui.NewSignal(int64(0)), customToMS: ui.NewSignal(int64(0))}
}

func normalizeThemeMode(mode string) string {
	switch mode {
	case ThemeModeLight, ThemeModeDark, ThemeModeSystem:
		return mode
	default:
		return ThemeModeSystem
	}
}

func newWindowState(sharedSnap *ui.Signal[*domain.Snapshot], initialTray TrayConfig, onTrayChange func(TrayConfig), host HostActions) *windowState {
	snap := sharedSnap
	if snap == nil {
		snap = ui.NewSignalFunc[*domain.Snapshot](nil, nil)
	}
	idle := host.IdleMinutes
	if idle <= 0 {
		idle = 5
	}
	retention := 365
	if host.RetentionDays != nil {
		retention = *host.RetentionDays
	}
	state := &windowState{
		navigation:     ui.NewSignalFunc(pageHistory{index: -1}, nil),
		devicePane:     ui.NewSignal(deviceLivePane),
		deviceMetric:   ui.NewSignal(domain.CPU),
		deviceID:       ui.NewSignal(""),
		recording:      ui.NewSignal(host.HistorySettings),
		aiSettings:     host.AISettings,
		aiEnabled:      ui.NewSignal(!host.AISettings.Disabled),
		snap:           snap,
		page:           ui.NewSignal(PageOverview),
		settingsTab:    ui.NewSignal(settingsGeneral),
		sysTab:         ui.NewSignal(SysTabOverview),
		sysMode:        ui.NewSignal(SysModeLive),
		appFilter:      newAppFilter(),
		computeSort:    ui.NewSignal("cpu"),
		computeDesc:    ui.NewSignal(true),
		aiAgent:        ui.NewSignal("all"),
		aiTab:          ui.NewSignal(aiUsage),
		agentMode:      ui.NewSignal(agentLive),
		agentOpen:      ui.NewSignal(""),
		aiChartMode:    ui.NewSignal("total"),
		trayCfg:        ui.NewSignalFunc(initialTray.normalized(), nil),
		onTrayChange:   onTrayChange,
		sidebarOpen:    ui.NewSignal(host.SidebarOpen),
		rangeState:     newRangeState(),
		exportRange:    newRangeState(),
		activityMetric: ui.NewSignal(domain.ActivityMonitor),
		activityApp:    ui.NewSignal(""),
		activityOpen: map[domain.ResourceMask]*ui.Signal[bool]{
			domain.ActivityMonitor: ui.NewSignal(true),
			domain.KeyboardMonitor: ui.NewSignal(true),
			domain.AIMonitor:       ui.NewSignal(true),
		},
		keyboard:       ui.NewSignal(host.KeyboardEnabled),
		theme:          ui.NewSignal(normalizeThemeMode(host.Theme)),
		autostart:      ui.NewSignal(host.Autostart),
		startHidden:    ui.NewSignal(host.StartHidden),
		idleMinutes:    ui.NewSignal(idle),
		retentionDays:  ui.NewSignal(retention),
		dbStats:        ui.NewSignalFunc[*domain.DBStats](nil, nil),
		statsFailed:    ui.NewSignal(false),
		loginError:     ui.NewSignal(""),
		settingsNotice: ui.NewSignal(""),
	}
	if host.TraySelection != nil {
		state.trayCfg = host.TraySelection
	}
	state.setSeparateRanges(host.SeparateRanges)
	return state
}

func (st *appState) post(fn func()) {
	if !st.alive.Load() {
		return
	}
	if st.ctx != nil {
		st.ctx.Post(func() {
			if st.alive.Load() {
				fn()
			}
		})
	}
}

func (st *appState) updateTray(fn func(*TrayConfig)) {
	next := st.trayCfg.Peek()
	fn(&next)
	next = next.normalized()
	st.trayCfg.Set(next)
	if st.onTrayChange != nil {
		st.onTrayChange(next)
	}
}

func (st *rangeState) selectPreset(r domain.Range) {
	st.selectedRange.Set(r)
	st.customFromMS.Set(0)
	st.customToMS.Set(0)
	if st.target != nil {
		st.target.Select(r)
	}
}

func (st *rangeState) selectCustom(fromMS, toMS int64) {
	if toMS <= fromMS {
		return
	}
	st.selectedRange.Set(domain.Custom)
	st.customFromMS.Set(fromMS)
	st.customToMS.Set(toMS)
	if st.target != nil {
		st.target.SelectCustom(fromMS, toMS)
	}
}

func (st *rangeState) rangeLabel() string {
	return formatRangeLabel(st.selectedRange.Get(), st.customFromMS.Get(), st.customToMS.Get())
}

func formatRangeLabel(r domain.Range, from, to int64) string {
	switch r {
	case domain.Last24Hours:
		return locales.Last24Hours()
	case domain.Today:
		return locales.DayOne()
	case domain.Days3:
		return locales.DaysThree()
	case domain.Days7:
		return locales.WeekOne()
	case domain.Days14:
		return locales.WeeksTwo()
	case domain.Days30:
		return locales.DaysThirty()
	case domain.AllTime:
		return locales.AllTime()
	case domain.Days90:
		return locales.DaysNinety()
	case domain.Custom:
		if from > 0 && to > from {
			s := time.UnixMilli(from).Local()
			if isHourlyPeriod(from, to) {
				return s.Format("01/02 15:04") + " – " + time.UnixMilli(to).Local().Format("01/02 15:04")
			}
			// End bound is exclusive midnight of next day, so subtract 1ms for display date.
			e := time.UnixMilli(to - 1).Local()
			if s.Format("2006-01-02") == e.Format("2006-01-02") {
				return s.Format("01/02")
			}
			return fmt.Sprintf("%s – %s", s.Format("01/02"), e.Format("01/02"))
		}
		return locales.Custom()
	default:
		if r <= 0 {
			return locales.DayOne()
		}
		return fmt.Sprintf(locales.Days(), int(r))
	}
}

func (st *appState) setSidebarOpen(on bool) {
	st.sidebarOpen.Set(on)
	if st.host.SetSidebarOpen != nil {
		st.host.SetSidebarOpen(on)
	}
}

// Destination carries the clicked metric even when CPU and GPU share a tab.
type Destination struct {
	DeviceUsage bool
	AgentAlerts bool
	Agent       string
	UsageAgent  string
	Page        string
	DeviceID    string
	SettingsTab string
	Metric      domain.ResourceMask
	App, AppID  string
	AllApps     bool
}

func (st *appState) openDestination(target Destination) {
	st.scroll.ScrollTo(0, 0)
	if target.Page == PageSettings && target.SettingsTab != "" {
		st.openSettings(target.SettingsTab)
		return
	}
	if target.Page == PageSystem && target.DeviceID != "" {
		st.deviceID.Set(target.DeviceID)
		st.openLiveSystem(sysTabDevices)
		if target.DeviceUsage {
			if target.Metric == domain.CPU || target.Metric == domain.Memory {
				st.deviceMetric.Set(target.Metric)
			}
			st.devicePane.Set(deviceUsagePane)
			return
		}
		if st.deviceJump != nil {
			st.deviceJump.Set(target)
		}
		return
	}
	if target.Page == PageAI {
		if target.Agent != "" {
			st.agentOpen.Set(target.Agent)
			st.agentMode.Set(agentLive)
			st.aiTab.Set(aiResources)
		} else if target.AgentAlerts {
			if st.page.Get() != PageAI && st.pageRanges != nil {
				if st.pageRanges[PageAI].preset == domain.Custom {
					st.pageRanges[PageAI] = rangeSelection{preset: domain.Today}
				}
			} else if st.selectedRange.Peek() == domain.Custom {
				st.selectPreset(domain.Today)
			}
			st.agentMode.Set(agentRecords)
			st.aiTab.Set(aiResources)
		} else {
			st.aiTab.Set(aiUsage)
		}
		st.aiAgent.Set(cmp.Or(target.UsageAgent, "all"))
	}
	if target.Page != PageSystem || target.Metric == 0 {
		st.navigate(target.Page)
		return
	}
	tab := SysTabCompute
	switch target.Metric {
	case domain.Memory:
		tab = SysTabMem
	case domain.Network:
		tab = SysTabNet
	case domain.Disk:
		tab = SysTabDisk
	case domain.CPU, domain.GPU:
		col := "cpu"
		if target.Metric == domain.GPU {
			col = "gpu"
		}
		st.computeSort.Set(col)
		st.computeDesc.Set(true)
	}
	if target.AllApps {
		st.appFilter.query.Set("")
		st.appFilter.pinned.Set(nil)
	} else if target.App != "" {
		st.appFilter.query.Set("")
		st.appFilter.pinned.Set([]comparedApp{{id: target.AppID, name: target.App}})
	}
	st.openLiveSystem(tab)
	if target.App != "" || target.AllApps {
		st.post(func() {
			if st.page.Peek() != PageSystem || st.sysTab.Peek() != tab || !st.ranking.Valid() {
				return
			}
			st.rankingExpanded.Set(target.AllApps)
			st.ranking.ScrollIntoView(ui.ScrollIntoViewOptions{Align: s.Start})
		})
	}
}

func (st *appState) openLiveSystem(tab string) {
	st.sysMode.Set(SysModeLive)
	if tab == sysTabDevices {
		st.devicePane.Set(deviceLivePane)
	}
	st.sysTab.Set(tab)
	st.page.Set(PageSystem)
}

func (st *appState) navigate(page string) {
	if page == PageSystem {
		st.openLiveSystem(SysTabOverview)
		return
	}
	st.page.Set(page)
}

func (st *appState) toggleSidebar() {
	st.setSidebarOpen(!st.sidebarOpen.Peek())
}

func (st *appState) toggleKeyboard(on bool) {
	st.keyboard.Set(on)
	if st.host.SetKeyboard != nil {
		st.host.SetKeyboard(on)
	} else if st.dash != nil {
		st.dash.SetKeyboard(on)
	}
	if on && runtime.GOOS == "darwin" && st.host.RequestPermission != nil {
		st.host.RequestPermission(PermInputMonitoring)
	}
}

func (st *appState) setTheme(mode string) {
	mode = normalizeThemeMode(mode)
	st.theme.Set(mode)
	if st.host.SetTheme != nil {
		st.host.SetTheme(mode)
	}
}

func (st *appState) setAutostart(on bool) {
	st.autostart.Set(on)
	if st.host.SetAutostart == nil {
		return
	}
	if err := st.host.SetAutostart(on); err != nil {
		st.autostart.Set(!on)
		st.loginError.Set(fmt.Sprintf(locales.LoginError(), err))
		return
	}
	st.loginError.Set("")
}

func (st *appState) setStartHidden(on bool) {
	st.startHidden.Set(on)
	if st.host.SetStartHidden != nil {
		st.host.SetStartHidden(on)
	}
}

func (st *appState) setIdleMinutes(mins int) {
	st.idleMinutes.Set(mins)
	if st.dash != nil {
		st.dash.SetIdleMinutes(mins)
	}
}

func (st *appState) setRetentionDays(days int) {
	if st.dash != nil {
		st.dash.SetRetentionDays(days)
	}
}

func (st *appState) openPermission(kind string) {
	if st.host.OpenPermission != nil {
		st.host.OpenPermission(kind)
	}
}

func (st *appState) showDBInFolder() {
	if st.host.ShowDBInFolder != nil {
		st.host.ShowDBInFolder()
	}
}

func (st *rangeState) currentWindow() domain.Window {
	return domain.ResolveWindow(time.Now(), st.selectedRange.Peek(), st.customFromMS.Peek(), st.customToMS.Peek())
}

func (st *appState) refreshDBStats() {
	if st.dash == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		stats, err := st.dash.Stats(ctx)
		st.post(func() {
			if err != nil {
				st.dbStats.Set(nil)
				st.statsFailed.Set(true)
				return
			}
			st.statsFailed.Set(false)
			st.dbStats.Set(&stats)
		})
	}()
}

func (st *appState) clearData(scope string) {
	if st.dash == nil || !st.storageBusy.CompareAndSwap(false, true) {
		return
	}

	st.settingsNotice.Set(locales.Clearing())
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		err := st.dash.Clear(ctx, scope)
		st.storageBusy.Store(false)
		st.post(func() {
			if errors.Is(err, domain.ErrClearCompact) {
				st.settingsNotice.Set(locales.CompactWarning())
				st.refreshDBStats()
				return
			}
			if err != nil {
				st.settingsNotice.Set(fmt.Sprintf(locales.ClearError(), err))
				return
			}
			st.settingsNotice.Set(locales.Cleared())
			st.refreshDBStats()
		})
	}()
}

func (st *appState) exportData(format string) {
	if st.host.ExportData == nil || !st.storageBusy.CompareAndSwap(false, true) {
		return
	}

	win := st.exportRange.currentWindow()
	go func() {
		path, err := st.host.ExportData(format, win)
		st.storageBusy.Store(false)
		st.post(func() {
			if err != nil {
				st.settingsNotice.Set(fmt.Sprintf(locales.ExportError(), err))
				return
			}
			if path == "" {
				return
			}
			st.settingsNotice.Set(locales.Exported(filepath.Base(path)))
		})
	}()
}

// startBridge marshals Dashboard snapshots onto the UI thread via c.Post,
// coalescing bursts so at most one Post closure is queued at a time.
func (st *appState) startBridge(c *ui.Context, onSnapshot func(*domain.Snapshot)) {
	st.alive.Store(true)
	st.ctx = c
	done := make(chan struct{})

	ui.OnCleanup(func() {
		st.alive.Store(false)
		close(done)
	})

	if st.dash == nil {
		return
	}
	updates := st.dash.Updates()
	if updates == nil {
		return
	}

	var (
		pending atomic.Bool
		latest  atomic.Pointer[domain.Snapshot]
	)

	go func() {
		for {
			select {
			case <-done:
				return
			case snap, ok := <-updates:
				if !ok {
					return
				}
				latest.Store(snap)
				if pending.CompareAndSwap(false, true) {
					c.Post(func() {
						pending.Store(false)
						if !st.alive.Load() {
							return
						}
						cur := latest.Load()
						if cur == nil {
							return
						}
						want := st.selectedRange.Peek()
						if cur.Selected != 0 && cur.Selected != want {
							return
						}
						if want == domain.Custom && (cur.CustomFromMS != st.customFromMS.Peek() || cur.CustomToMS != st.customToMS.Peek()) {
							return
						}
						if prev := st.snap.Peek(); prev != nil && prev.RollingUp && !cur.RollingUp && st.page.Peek() == PageSettings && st.settingsTab.Peek() == settingsStorage {
							st.refreshDBStats()
						}
						st.snap.Set(cur)
						if st.host.SetKeyboard == nil {
							st.keyboard.Set(cur.KeyboardEnabled)
						}
						if cur.IdleMinutes > 0 {
							st.idleMinutes.Set(cur.IdleMinutes)
							if st.retentionDays.Peek() != cur.RetentionDays {
								st.retentionDays.Set(cur.RetentionDays)
								if st.page.Peek() == PageSettings && st.settingsTab.Peek() == settingsStorage {
									st.refreshDBStats()
								}
							}
						}
						if onSnapshot != nil {
							onSnapshot(cur)
						}
					})
				}
			}
		}
	}()
}

func latestSystem(snap *domain.Snapshot) *domain.SystemPoint {
	if snap == nil || len(snap.Recent) == 0 {
		return nil
	}
	pt := snap.Recent[len(snap.Recent)-1]
	return &pt
}

func collectorVisible(source string, off domain.ResourceMask) bool {
	switch {
	case source == "app_usage":
		return off&domain.ActivityMonitor == 0
	case source == "key_stats":
		return off&domain.KeyboardMonitor == 0
	case source == "sys_metrics":
		return domain.SystemMetrics&^off != 0
	case strings.HasPrefix(source, "ai:"):
		return off&domain.AIMonitor == 0
	}
	return true
}

func firstHealthIssue(snap *domain.Snapshot, off domain.ResourceMask) *domain.Status {
	if snap == nil {
		return nil
	}
	for i := range snap.Status {
		cs := snap.Status[i]
		if (cs.State == domain.NeedsPermission || cs.State == domain.Error) && collectorVisible(cs.Source, off) {
			return &cs
		}
	}
	return nil
}

func permissionKindForStatus(cs domain.Status) string {
	if cs.Permission == domain.InputMonitoring {
		return PermInputMonitoring
	}
	return ""
}

func permissionName(p domain.Permission) string {
	switch p {
	case domain.InputMonitoring:
		return locales.InputMonitoring()
	case domain.KeyboardDevice:
		return locales.KeyboardAccess()
	case domain.DesktopSession:
		return locales.DesktopAccess()
	case domain.SessionFolder:
		return locales.SessionRead()
	}
	return string(p)
}
