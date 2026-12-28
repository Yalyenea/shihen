package ui

import (
	"shihen/internal/domain"
	"shihen/internal/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The popover shows live limits even when the dashboard is viewing an older range.
func quotaRefreshButton(snap *ui.Signal[*domain.Snapshot], filter func() string, refresh func(string), live bool) {
	if refresh == nil {
		return
	}
	type state struct {
		agent string
		busy  bool
	}
	current := ui.NewMemo(func() state {
		f := snap.Get()
		if f == nil || !live && f.Selected == domain.Custom && f.CustomToMS <= f.AsOfMS {
			return state{}
		}
		agent := "all"
		if filter != nil {
			agent = filter()
		}
		var choice state
		for _, src := range f.QuotaSources {
			if agent == "all" || agent == src.Agent {
				choice.agent = agent
				choice.busy = choice.busy || src.Refreshing
			}
		}
		return choice
	})
	ui.Show(func() bool { return current.Get().agent != "" }, func() {
		busy := func() bool { return current.Get().busy }
		label := func() string {
			if agent := current.Get().agent; agent != "all" {
				return locales.RefreshAgentQuota(friendlyAgent(agent, ""))
			}
			return locales.RefreshQuotas()
		}
		button := ui.Row()
		if filter != nil {
			button.Style(stInlineLink, s.Align(s.Center), s.Gap(6), s.Padding(5, 8), s.NoShrink(true))
		} else {
			button.Style(stIconBtn, s.Width(28), s.Height(26))
		}
		button.Role(ui.RoleButton).Focusable().Label(label).Tooltip(label).Disabled(busy).OnClick(func() { refresh(current.Peek().agent) }).Children(func() {
			size := s.Of(s.Width(14), s.Height(14))
			ui.Show(busy, func() { ui.Spinner().Style(size) }, func() { ui.Icon(icoRefresh).Style(size) })
			if filter != nil {
				ui.Text(locales.RefreshQuotas())
			}
		})
	})
}
