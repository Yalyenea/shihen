package ui

import (
	"slices"

	"shihen/internal/domain"
	"shihen/internal/locales"
	"shihen/internal/remote"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Only the visible page and its subpage belong in navigation history. Changing
// a date, filtering a list or receiving a new sample should not add a stop.
type pageLocation struct {
	page, tab, mode, device string
	devicePane              string
}

type pageHistory struct {
	entries []pageLocation
	index   int
}

func (st *appState) location() pageLocation {
	p := pageLocation{page: st.page.Get()}
	switch p.page {
	case PageSettings:
		p.tab = st.settingsTab.Get()
	case PageAI:
		p.tab = st.aiTab.Get()
		if p.tab == aiResources {
			p.mode = st.agentMode.Get()
		}
	case PageSystem:
		p.tab = st.activeSystemTab(st.systemTabs(st.disabled()))
		switch p.tab {
		case sysTabDevices:
			p.device = st.deviceID.Get()
			if p.device != "" && p.device != remote.TotalID {
				p.devicePane = st.devicePane.Get()
			}
		case SysTabCompute, SysTabMem, SysTabDisk, SysTabNet:
			p.mode = st.sysMode.Get()
		}
	}
	return p
}

func (st *appState) bindHistory(c *ui.Context) {
	ui.Watch(st.location, func(p, _ pageLocation) {
		h := st.navigation.Peek()
		if len(h.entries) > 0 && h.entries[h.index] == p {
			return
		}
		h.entries = append(h.entries[:h.index+1], p)
		h.index = len(h.entries) - 1
		st.navigation.Set(h)
	})
	key := func(k ui.Key, step int) {
		ui.Shortcut(ui.Cmd, k, func() {
			if !c.FocusTakesText() && !c.FocusInOverlay() {
				st.moveHistory(step)
			}
		})
	}
	key(ui.KeyLeft, -1)
	key(ui.KeyRight, 1)
}

func (st *appState) reachable(p pageLocation, off domain.ResourceMask) bool {
	if !st.pageEnabled(p.page, off) {
		return false
	}
	if p.page != PageSystem {
		return true
	}
	if p.tab != sysTabDevices {
		return slices.ContainsFunc(sysTabItems(off), func(item sysTabItem) bool { return item.ID == p.tab })
	}
	if st.deviceList == nil {
		return false
	}
	switch p.device {
	case "":
		return true
	case remote.LocalID:
		return off&domain.SystemMetrics != domain.SystemMetrics && hasActiveDevices(st.deviceList.Get())
	case remote.TotalID:
		return hasActiveDevices(st.deviceList.Get())
	}
	return slices.ContainsFunc(st.deviceList.Get(), func(d remote.Device) bool { return d.ID == p.device && !d.Paused })
}

func (st *appState) historyTarget(step int) int {
	h := st.navigation.Get()
	off := st.disabled()
	for i := h.index + step; i >= 0 && i < len(h.entries); i += step {
		if h.entries[i] != h.entries[h.index] && st.reachable(h.entries[i], off) {
			return i
		}
	}
	return -1
}

func (st *appState) moveHistory(step int) {
	i := st.historyTarget(step)
	if i < 0 {
		return
	}
	h := st.navigation.Peek()
	h.index = i
	st.navigation.Set(h)
	p := h.entries[i]
	switch p.page {
	case PageSettings:
		st.settingsTab.Set(p.tab)
	case PageAI:
		st.aiTab.Set(p.tab)
		if p.tab == aiResources {
			st.agentMode.Set(p.mode)
		}
	case PageSystem:
		st.sysTab.Set(p.tab)
		if p.mode != "" {
			st.sysMode.Set(p.mode)
		}
		if p.tab == sysTabDevices {
			st.deviceID.Set(p.device)
			if p.devicePane != "" {
				st.devicePane.Set(p.devicePane)
			}
		}
	}
	st.page.Set(p.page)
}

func historyButtons(st *appState, tight func() bool) {
	button := func(step int, icon *ui.SVG, label string, key ui.Key) {
		disabled := func() bool { return st.historyTarget(step) < 0 }
		ui.Box().Style(stIconBtn, s.Width(29), s.When(tight, s.Width(25)),
			s.When(disabled, s.Opacity(.34), s.Cursor(s.CursorDefault))).
			Role(ui.RoleButton).Label(label).Tooltip(label + "  " + ui.ShortcutText(ui.Cmd, key)).
			Disabled(disabled).OnClick(func() { st.moveHistory(step) }).Children(func() {
			ui.Icon(icon).Style(s.Width(16), s.Height(16))
		})
	}
	button(-1, icoChevronLeft, locales.NavBack(), ui.KeyLeft)
	button(1, icoChevronRight, locales.NavForward(), ui.KeyRight)
}
