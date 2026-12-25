package ui

import (
	"cmp"
	"maps"
	"slices"
	"strings"

	"shihen/internal/domain"
	"shihen/internal/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func detailActivity(st *appState, metric domain.ResourceMask, label string) {
	open := st.activityOpen[metric]
	ui.Show(func() bool { return len(st.activityDays.Get()) > 0 }, func() {
		st.section().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Wrap(true), s.Gap(6)).Children(func() {
				title := locales.ActivityYear() + " · " + label
				ui.Text(title).Style(stSecTitle, s.Cursor(s.CursorPointer)).OnClick(func() { open.Set(!open.Peek()) })
				ui.Spacer()
				if metric == domain.ActivityMonitor {
					ui.Show(open, func() { activityAppPicker(st) })
				}
				toggle := ui.CollapsibleBase(open)
				action := func() string {
					if open.Get() {
						return locales.HideActivity()
					}
					return locales.ShowActivity()
				}
				toggle.Trigger.Label(func() string { return action() + " · " + title }).Style(stInlineLink, s.Align(s.Center)).Children(func() {
					ui.Text(action)
				})
			})
			ui.Show(open, func() {
				data := ui.NewMemo(func() *activityScale {
					days := st.filteredActivityDays(metric)
					return activityStats(days, metric)
				})
				activityCanvas(st, data, []choice[domain.ResourceMask]{{metric, label}})
			})
		})
	})
}

// Filter a shallow copy so the overview and other pages keep the original totals.
func (st *appState) filteredActivityDays(metric domain.ResourceMask) []domain.ActivityDay {
	days := st.activityDays.Get()
	switch metric {
	case domain.ActivityMonitor:
		if id := st.activityApp.Get(); id != "" {
			days = slices.Clone(days)
			for i := range days {
				app, ok := days[i].Apps[id]
				days[i].ActiveMS = app.ActiveMS
				if !ok {
					days[i].Observed &^= domain.ActivityMonitor
				}
			}
		}
	case domain.AIMonitor:
		if agent := st.aiAgent.Get(); agent != "all" {
			days = slices.Clone(days)
			for i := range days {
				tokens, ok := days[i].TokensByAgent[agent]
				days[i].AITokens = tokens
				if !ok {
					days[i].Observed &^= domain.AIMonitor
				}
			}
		}
	}
	return days
}

// Use the latest name for each ID, even if the selected range has no usage.
func activityAppPicker(st *appState) {
	names := ui.NewMemoFunc(func() map[string]string {
		byID := make(map[string]string)
		for _, day := range st.activityDays.Get() {
			for id, app := range day.Apps {
				byID[id] = app.Name
			}
		}
		counts := make(map[string]int)
		for _, name := range byID {
			counts[name]++
		}
		for id, name := range byID {
			if counts[name] > 1 {
				byID[id] = name + " · " + id
			}
		}
		return byID
	}, maps.Equal[map[string]string, map[string]string])
	ui.Watch(func() bool {
		id := st.activityApp.Get()
		_, ok := names.Get()[id]
		return id != "" && !ok
	}, func(missing, _ bool) {
		if missing {
			st.activityApp.Set("")
		}
	})
	sel := ui.SelectBase(st.activityApp)
	sel.Trigger.Label(locales.ActivityAppFilter()).Style(stInlineLink, s.Gap(5), s.Align(s.Center), s.MaxWidth(220),
		s.When(func() bool { return sel.Open() || st.activityApp.Get() != "" }, s.Background(colActiveBg), s.TextColor(colInk)),
	).Children(func() {
		ui.Icon(icoFilter).Style(stPickerIcon)
		ui.Text(func() string {
			if id := st.activityApp.Get(); id != "" {
				return names.Get()[id]
			}
			return locales.ActivityAllApps()
		}).Style(s.SingleLine(true))
	})
	sel.Popup(func(panel ui.Element) {
		panel.Scrollbars(false).Style(s.Background(colCanvas), s.Padding(6), s.Radius(12), s.MinWidth(160), s.MaxWidth(320), s.MaxHeight(320), s.Overflow(s.Scroll),
			s.Shadow(s.BoxShadow{Y: 8, Blur: 24, Color: s.RGBA(0, 0, 0, .14)}))
		apps := names.Peek()
		ids := slices.SortedFunc(maps.Keys(apps), func(a, b string) int {
			return cmp.Or(strings.Compare(strings.ToLower(apps[a]), strings.ToLower(apps[b])), strings.Compare(a, b))
		})
		for _, id := range append([]string{""}, ids...) {
			label := apps[id]
			if id == "" {
				label = locales.ActivityAllApps()
			}
			sel.Item(id).Label(label).Style(s.Padding(7, 10), s.Radius(7), s.FontSize(12), s.TextColor(colMuted), s.Cursor(s.CursorPointer),
				s.When(func() bool { return st.activityApp.Get() == id }, s.TextColor(colAccent), s.FontWeight(s.Semibold)),
				s.Focused(s.Background(colHover))).Children(func() { ui.Text(label).Style(s.SingleLine(true)) })
		}
	}, ui.Placement{Side: ui.SideBottom, Align: s.End, Offset: 6})
}
