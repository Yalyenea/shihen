package ui

import (
	"context"
	"strings"

	"shihen/internal/domain"
	"shihen/internal/locales"
	"shihen/internal/remote"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	deviceLivePane  = "live"
	deviceInfoPane  = "info"
	deviceUsagePane = "usage"
)

func RemoteNotification(n remote.LoadNotice) (string, string) {
	metric := "CPU"
	if n.Metric == domain.Memory {
		metric = locales.Memory()
	}
	body := []string{fmtPct(&n.Percent) + " · " + locales.RemoteLoadDuration()}
	for _, agents := range []bool{false, true} {
		ranked := n.Usage.Ranked(n.Metric, agents)
		if len(ranked) == 0 {
			continue
		}
		top := ranked[0]
		name, label := top.Name, locales.RemoteHighest()
		if agents {
			name, label = friendlyAgent(top.Name, ""), "Agent"
		}
		value := ""
		if n.Metric == domain.Memory {
			if *top.Memory == 0 {
				continue
			}
			value = fmtBinarySize(*top.Memory)
		} else {
			if *top.CPU < .05 {
				continue
			}
			value = fmtPct(top.CPU)
		}
		body = append(body, label+" · "+name+"  "+value)
	}
	return locales.RemoteHighLoad(n.Device.Name, metric), strings.Join(body, "\n")
}

func deviceUsage(st *appState, id string, selected func() remote.Row, snap *ui.Signal[*domain.Snapshot]) {
	active, hidden := ui.Current().WindowActive(), ui.Current().WindowHidden()
	metric := st.deviceMetric
	available := ui.NewMemo(func() domain.ResourceMask { return deviceResources(selected().Latest()) & (domain.CPU | domain.Memory) })
	ui.Watch(available.Get, func(mask, _ domain.ResourceMask) {
		if mask == domain.CPU || mask == domain.Memory {
			metric.Set(mask)
		}
	})
	ui.DynamicOn(available.Get, func(mask domain.ResourceMask) {
		if mask != 0 {
			resourcePlots(st, snap, metric, false, (domain.CPU|domain.Memory)&^mask)
			return
		}
		ui.Row().Style(s.Align(s.Center), s.Gap(10), s.MinHeight(44)).Label(func() string {
			if metric.Get() == domain.Memory {
				return locales.RemoteUsage() + " · " + locales.Memory()
			}
			return locales.RemoteUsage() + " · CPU"
		}).Children(func() {
			ui.Text(func() string {
				if selected().Latest() != nil {
					return locales.NoMonitors()
				}
				if selected().Err != nil {
					return locales.RemoteUsageFailed()
				}
				return locales.Loading()
			}).Style(stMuted)
			ui.Show(func() bool { return selected().Err != nil }, func() {
				ui.Text(locales.RemoteRetry()).Style(stInlineLink, s.TextColor(colAccent)).Role(ui.RoleButton).Focusable().OnClick(func() { st.host.Devices.Retry(id); st.refreshDevices() })
			})
		})
	})
	expanded := [2]*ui.Signal[bool]{ui.NewSignal(false), ui.NewSignal(false)}
	render := func(read func() remote.Usage) {
		ui.DynamicOn(available.Get, func(mask domain.ResourceMask) {
			if mask != 0 {
				usageColumns(st, read, metric, mask, expanded)
			}
		})
	}
	ui.Show(func() bool { return available.Get() != 0 && !hidden.Get() && active.Get() }, func() {
		if id == remote.LocalID {
			u := ui.NewMemoFunc(func() remote.Usage { return remote.UsageFromSnapshot(st.snap.Get(), st.disabled()) }, nil)
			render(u.Get)
			return
		}
		ui.OnCleanup(st.host.Devices.BeginUsageView(id))
		retry := ui.NewSignal(0)
		ui.DynamicOn(retry.Get, func(_ int) {
			ctx, cancel := context.WithCancel(context.Background())
			ui.OnCleanup(cancel)
			result := ui.NewSignal[*remote.Usage](nil)
			failure := ui.NewSignal("")
			go func() {
				err := st.host.Devices.Inspect(ctx, id, func(u remote.Usage) bool {
					st.post(func() {
						if ctx.Err() == nil {
							result.Set(&u)
						}
					})
					return ctx.Err() == nil
				})
				if err != nil {
					st.post(func() {
						if ctx.Err() != nil {
							return
						}
						if err == remote.ErrUsageUnavailable {
							failure.Set(locales.RemoteUsageDenied())
						} else {
							failure.Set(locales.RemoteUsageFailed())
						}
					})
				}
			}()
			ui.DynamicOn(failure.Get, func(msg string) {
				if msg != "" {
					ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
						ui.Text(msg).Style(stMuted)
						ui.Text(locales.RemoteRetry()).Style(stInlineLink, s.TextColor(colAccent)).Role(ui.RoleButton).Focusable().OnClick(func() { retry.Set(retry.Peek() + 1) })
					})
					return
				}
				ui.Show(func() bool { return result.Get() != nil }, func() { render(func() remote.Usage { return *result.Get() }) }, func() { ui.Text(locales.Loading()).Style(stMuted) })
			})
		})
	})
}

func usageColumns(st *appState, read func() remote.Usage, metric *ui.Signal[domain.ResourceMask], available domain.ResourceMask, expanded [2]*ui.Signal[bool]) {
	width := settingsWidth(st)
	compact := ui.NewMemo(func() bool { return width() < 815 })
	tracks := []s.Track{s.Fr(1)}
	if available&domain.CPU != 0 {
		tracks = append(tracks, s.Fixed(60))
	}
	if available&domain.Memory != 0 {
		tracks = append(tracks, s.Fixed(88))
	}
	cols := s.Of(s.Width(s.Fill), s.Gap(10), s.Align(s.Center), s.MinHeight(32), s.Columns(s.Tracks(tracks...)))
	ui.Box().Style(s.Width(s.Fill), s.Columns(s.Repeat(2, s.Fr(1))), s.Gap(32), s.When(compact.Get, s.Columns(s.Repeat(1, s.Fr(1))), s.Gap(18))).Children(func() {
		for i, agents := range []bool{false, true} {
			title, empty, color := locales.RemotePrograms(), locales.RemoteNoApps(), colAccent
			if agents {
				title, empty, color = locales.AgentResources(), locales.RemoteNoAgents(), colTeal
			}
			rows := ui.NewMemoFunc(func() []remote.UsageRow { return read().Ranked(metric.Get(), agents) }, nil)
			value := func(row remote.UsageRow) float64 {
				if metric.Get() == domain.Memory && row.Memory != nil {
					return float64(*row.Memory)
				}
				if row.CPU != nil {
					return *row.CPU
				}
				return 0
			}
			limit := func() int {
				if compact.Get() {
					return 3
				}
				return 5
			}
			st.section().Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(4)).Children(func() {
				ui.Box().Style(cols).Children(func() {
					ui.Text(title).Style(stSecTitle, s.SingleLine(true))
					resourceSortHeaders(metric, available)
				})
				ui.Show(func() bool { return len(rows.Get()) == 0 }, func() { ui.Text(empty).Style(stMuted) })
				// Keep the tooltip and focus anchors mounted as ranks change.
				ui.ForStore(func() []remote.UsageRow {
					all := rows.Get()
					if !expanded[i].Get() {
						all = all[:min(len(all), limit())]
					}
					return all
				}, func(r remote.UsageRow) string { return r.Name }, func(row *ui.Store[remote.UsageRow]) {
					name := row.Peek().Name
					if agents {
						name = friendlyAgent(name, "")
					}
					ui.Box().Style(cols).Children(func() {
						ui.Row().Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(12), s.Align(s.Center)).Children(func() {
							ui.Text(name).Style(stBody, s.Grow(1), s.MinWidth(0), s.SingleLine(true)).TruncateMiddle().Tooltip(name)
							ui.Box().Style(s.Width(s.Percent(31)), s.MaxWidth(108), s.NoShrink(true)).Children(func() {
								ui.Dynamic(func() {
									var fraction float64
									if list := rows.Get(); len(list) > 0 && value(list[0]) > 0 {
										fraction = value(row.Get()) / value(list[0])
									}
									slimBar(min(100, fraction*100), color, 4)
								})
							})
						})
						if available&domain.CPU != 0 {
							ui.Text(func() string { return fmtPct(row.Get().CPU) }).Style(stNum, s.TextAlign(s.End), s.When(func() bool { return metric.Get() == domain.CPU }, s.TextColor(color)))
						}
						if available&domain.Memory != 0 {
							ui.Text(func() string {
								if v := row.Get().Memory; v != nil {
									return fmtBinarySize(*v)
								}
								return "—"
							}).Style(stNum, s.TextAlign(s.End), s.When(func() bool { return metric.Get() == domain.Memory }, s.TextColor(color)))
						}
					})
				})
				ui.DynamicOn(func() int {
					if n := len(rows.Get()); n > limit() {
						return n
					}
					return 0
				}, func(n int) {
					if n > 0 {
						resourceMore(n, expanded[i])
					}
				})
			})
		}
	})
}
