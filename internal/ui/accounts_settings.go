package ui

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"shihen/internal/domain"
	"shihen/internal/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func accountSettings(st *appState) {
	manager := st.host.Accounts
	if manager == nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	ui.OnCleanup(cancel)
	busy := ui.NewSignal(false)
	notice := ui.NewSignal("")
	failed := ui.NewSignal(false)
	editing := ui.NewSignal(false)
	var original domain.APIAccount
	edit := func(a domain.APIAccount) {
		original = a
		notice.Set("")
		editing.Set(true)
	}
	closeEditor := func() {
		editing.Set(false)
		notice.Set("")
	}
	showError := func(text string) {
		failed.Set(true)
		notice.Set(text)
	}
	run := func(work func(context.Context) error, done func()) {
		if busy.Peek() {
			return
		}
		busy.Set(true)
		failed.Set(false)
		notice.Set(locales.AcctWorking())
		go func() {
			op, stop := context.WithTimeout(ctx, 45*time.Second)
			defer stop()
			err := work(op)
			st.post(func() {
				if ctx.Err() != nil {
					return
				}
				busy.Set(false)
				if err != nil {
					showError(accountErrorText(err))
					return
				}
				notice.Set("")
				if done != nil {
					done()
				}
			})
		}()
	}
	confirm := ui.NewSignal(false)
	remove := ui.NewSignal(domain.APIAccount{})
	ui.AlertDialog(confirm, func() string { return locales.AcctDeletePrompt(remove.Get().Name) }, locales.AcctDeleteHelp(),
		ui.AlertButton{Label: locales.Cancel()},
		ui.AlertButton{Label: locales.AcctConfirm(), Destructive: true, OnClick: func() {
			id := remove.Peek().ID
			run(func(ctx context.Context) error { return manager.Delete(ctx, id) }, closeEditor)
		}})
	status := func() {
		ui.Show(func() bool { return notice.Get() != "" }, func() {
			ui.Text(notice.Get).Style(stMuted, s.Width(s.Fill), s.TextColor(colTeal), s.When(busy, s.TextColor(colMuted)), s.When(failed, s.TextColor(colRose)))
		})
	}
	ui.Column().Style(s.Width(s.Fill), s.Gap(16)).Children(func() {
		ui.Show(func() bool { return !st.aiEnabled.Get() }, func() {
			ui.Text(locales.AcctPaused()).Style(stMuted, s.Width(s.Fill), s.TextColor(colAmber))
		})
		ui.Show(editing, func() {
			accountForm(st, original, busy, notice, showError, status, closeEditor, func() {
				remove.Set(original)
				confirm.Set(true)
			}, run)
		}, func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(5)).Children(func() {
				sectionHeader(locales.AcctHeading(), func() {
					ui.Text(locales.AcctAdd()).Style(stActionBtn, s.FontWeight(s.Semibold)).Disabled(busy).OnClick(func() { edit(domain.APIAccount{}) })
				})
				ui.Show(func() bool { return len(st.accountViews.Get()) > 0 }, func() { ui.Text(locales.AcctHelp()).Style(stMuted, s.Width(s.Fill), s.LineHeight(1.45)) })
			})
			status()
			ui.Dynamic(func() {
				list := st.accountViews.Get()
				if len(list) == 0 {
					ui.Text(locales.AcctEmptyHint()).Style(stMuted, s.Width(s.Fill))
					ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(6)).Children(func() {
						for _, id := range []string{domain.ProviderOpenCodeGo, domain.ProviderCommandCode, domain.ProviderOpenCodeZen, domain.ProviderDeepSeek, domain.ProviderOpenAI, domain.ProviderOpenRouter} {
							p := accountService(id)
							ui.Text(p.name).Style(stInlineLink, s.TextColor(colAccent)).Label(p.name).OnClick(func() { edit(domain.APIAccount{Provider: id}) })
						}
					})
					return
				}
				ui.Column().Style(s.Width(s.Fill)).Children(func() {
					ui.Row().Style(s.Width(s.Fill), s.Padding(2, 0, 6, 0), s.Align(s.Center)).Children(func() {
						ui.Text(locales.AcctConnected(strconv.Itoa(len(list)))).Style(stMicroLabel)
						ui.Spacer()
						ui.Text(locales.AcctSync()).Style(stMicroLabel)
					})
					for _, v := range list {
						settingsDivider()
						a := v.APIAccount
						on := ui.NewSignal(a.Enabled)
						ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center), s.Padding(6, 0)).Children(func() {
							ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
								ui.Text(a.Name).Style(stNum, s.SingleLine(true)).Tooltip(a.Name)
								source := a.EnvVar
								if source == "" {
									source = locales.AcctVault()
								}
								info := source
								if a.ProjectID != "" {
									info = a.ProjectID + " · " + info
								}
								if service := accountProviderName(a.Provider); !strings.EqualFold(service, a.Name) {
									info = service + " · " + info
								}
								ui.Text(info).Style(stMuted, s.SingleLine(true)).Tooltip(info)
							})
							switch {
							case v.Busy:
								ui.Text(locales.BillSyncing()).Style(stSubtle)
							case a.Enabled:
								ui.Text(locales.AcctRefresh()).Style(stInlineLink).Label(locales.AcctRefresh() + " · " + a.Name).Disabled(func() bool { return busy.Get() || !st.aiEnabled.Get() }).OnClick(func() {
									notice.Set("")
									st.refreshAccount(a.ID)
								})
							default:
								ui.Text(locales.BillPaused()).Style(stSubtle)
							}
							ui.Text(locales.AcctEdit()).Style(stInlineLink, s.TextColor(colAccent)).Label(locales.AcctEdit() + " · " + a.Name).Disabled(busy).OnClick(func() { edit(a) })
							ui.Switch(on, "").Label(locales.AcctSync() + " · " + a.Name).Disabled(busy).OnChange(func() {
								enabled := on.Peek()
								on.Set(a.Enabled)
								run(func(ctx context.Context) error { return manager.SetEnabled(ctx, a.ID, enabled) }, nil)
							})
						})
						if v.Error != nil {
							ui.Text(accountErrorText(v.Error)).Style(stMuted, s.TextColor(colRose), s.Width(s.Fill), s.Padding(0, 0, 6, 0))
						}
					}
				})
			})
		})
	})
}

func accountForm(st *appState, old domain.APIAccount, busy *ui.Signal[bool], notice *ui.Signal[string], showError func(string), status, cancel, remove func(), run func(func(context.Context) error, func())) {
	manager := st.host.Accounts
	editing := old.ID != ""
	initial := old.Provider
	if initial == "" {
		initial = domain.ProviderOpenCodeGo
	}
	provider := ui.NewSignal(initial)
	agents := ui.NewSignal(old.LocalAgents)
	showTools := ui.NewSignal(false)
	name, project := ui.NewSignal(old.Name), ui.NewSignal(old.ProjectID)
	endpoint, key := ui.NewSignal(old.Endpoint), ui.NewSignal("")
	startEnv := old.EnvVar
	if !editing {
		startEnv = accountService(initial).env
	}
	env, useEnv := ui.NewSignal(startEnv), ui.NewSignal(startEnv != "")
	picking := ui.NewSignal(old.Provider == "")
	choose := func(p accountProvider) {
		picking.Set(false)
		if provider.Peek() == p.id {
			return
		}
		key.Set("")
		agents.Set("")
		env.Set(p.env)
		project.Set("")
		endpoint.Set("")
		notice.Set("")
		provider.Set(p.id)
	}
	confirm := ui.NewSignal(false)
	submit := func(test, confirmed bool) {
		a := domain.APIAccount{LocalAgents: agents.Peek(), ID: old.ID, Name: strings.TrimSpace(name.Peek()), Provider: provider.Peek(), ProjectID: strings.TrimSpace(project.Peek()), Endpoint: strings.TrimSpace(endpoint.Peek())}
		if a.Name == "" {
			title := accountProviderName(a.Provider)
			a.Name = title
			existing := map[string]bool{}
			for _, v := range st.accountViews.Peek() {
				if v.ID != old.ID {
					existing[v.Name] = true
				}
			}
			for i := 2; existing[a.Name]; i++ {
				a.Name = title + " " + strconv.Itoa(i)
			}
		}
		if a.Provider == domain.ProviderBailian && !strings.HasPrefix(a.ProjectID, "ws_") {
			showError(locales.AcctMissingScope())
			return
		}
		if a.Provider == domain.ProviderCustom && !strings.HasPrefix(a.Endpoint, "https://") {
			showError(locales.AcctMissingUrl())
			return
		}
		var secret string
		if useEnv.Peek() {
			a.EnvVar = strings.TrimSpace(env.Peek())
			if a.EnvVar == "" {
				showError(locales.AcctNoVar())
				return
			}
			if !domain.ValidEnvName(a.EnvVar) {
				showError(locales.AcctBadEnv())
				return
			}
		} else {
			secret = strings.TrimSpace(key.Peek())
			if secret == "" && (!editing || old.EnvVar != "") {
				showError(locales.AcctNoKey())
				return
			}
		}
		if test {
			run(func(ctx context.Context) error { return manager.Test(ctx, a, secret) }, func() { notice.Set(locales.AcctTestOk()) })
			return
		}
		reset := old.EnvVar != a.EnvVar || old.ProjectID != a.ProjectID || secret != ""
		if editing && reset && !confirmed {
			confirm.Set(true)
			return
		}
		run(func(ctx context.Context) error {
			if editing {
				return manager.Update(ctx, a, secret)
			}
			return manager.Add(ctx, a, secret)
		}, func() {
			key.Set("")
			cancel()
			if editing && !reset {
				notice.Set(locales.AcctUpdated())
			} else {
				notice.Set(locales.AcctSaved())
			}
		})
	}
	ui.AlertDialog(confirm, locales.AcctReplace(), locales.AcctReplaceHelp(), ui.AlertButton{Label: locales.Cancel()}, ui.AlertButton{Label: locales.AcctReplaceYes(), Destructive: true, OnClick: func() { submit(false, true) }})
	field := func(label, placeholder string, value *ui.Signal[string], password bool) {
		ui.Column().Style(s.Width(s.Fill), s.Gap(5)).Children(func() {
			ui.Text(label).Style(stMicroLabel)
			ui.TextInput(value).Password(password).Placeholder(placeholder).Label(label).Style(s.Width(s.Fill), s.FontSize(13), s.Height(32), s.Padding(6, 1), s.Radius(0), s.BorderWidth(0, 0, 1, 0), s.BorderColor(colInk.Alpha(.14)), s.Background(colInk.Alpha(0)), s.Focused(s.BorderColor(colAccent))).OnChange(func() { notice.Set("") })
		})
	}
	size := ui.Current().Size()
	compact := func() bool {
		w := size.Get().Width
		if st.sidebarOpen.Get() {
			w -= sidebarWidth(w)
		}
		return w < 675
	}
	title, save := locales.AcctAdd(), locales.AcctSave()
	if editing {
		title = locales.AcctEdit() + " · " + old.Name
		save = locales.AcctUpdate()
	}
	ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
		ui.Text(title).Style(stSecTitle, s.SingleLine(true), s.Grow(1), s.MinWidth(0))
		ui.Text(locales.Cancel()).Style(stInlineLink).Disabled(busy).OnClick(func() { key.Set(""); cancel() })
	})
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Start), s.Gap(36)).Disabled(busy).Children(func() {
		if !editing {
			ui.Show(func() bool { return !compact() || picking.Get() }, func() {
				ui.Column().Style(s.Width(202), s.NoShrink(true), s.When(compact, s.Width(s.Fill)), s.Gap(8)).Children(func() {
					servicePicker(provider, choose)
				})
			})
		}
		ui.Show(func() bool { return editing || !compact() || !picking.Get() }, func() {
			ui.Column().Style(s.MinWidth(0), s.Grow(1), s.MaxWidth(680), s.Gap(18)).Children(func() {
				ui.DynamicOn(provider.Get, func(id string) {
					p := accountService(id)
					ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
						ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
							ui.Text(p.name).Style(stSecTitle, s.Grow(1), s.MinWidth(0), s.SingleLine(true))
							if !editing {
								ui.Show(compact, func() { ui.Text(locales.AcctChange()).Style(stInlineLink).OnClick(func() { picking.Set(true) }) })
							}
						})
						ui.Text(p.help()).Style(stMuted, s.Width(s.Fill), s.LineHeight(1.45))
					})
					if p.region != "" {
						ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(12)).Children(func() {
							ui.Text(locales.AcctRegion()).Style(stMicroLabel)
							for _, site := range accountProviders() {
								if site.name != p.name || editing && site.id != p.id {
									continue
								}
								ui.Text(site.region).Style(stRangeTab, s.When(func() bool { return site.id == provider.Get() }, stRangeTabActive)).Disabled(editing).OnClick(func() { choose(site) })
							}
						})
					}
					field(locales.AcctNickname(), accountProviderName(id), name, false)
					switch id {
					case domain.ProviderOpenAI:
						field(locales.AcctProject(), "proj_…", project, false)
					case domain.ProviderBailian:
						field(locales.AcctWorkspace(), "ws_…", project, false)
					case domain.ProviderCopilot:
						field(locales.AcctSlug(), "", project, false)
					case domain.ProviderDevin:
						field(locales.AcctOrg(), "org-…", project, false)
					case domain.ProviderCustom:
						if editing {
							ui.Text(old.Endpoint).Style(stMuted, s.Width(s.Fill))
						} else {
							field(locales.AcctUrl(), "https://example.com/balance", endpoint, false)
						}
					}
				})
				ui.Column().Style(s.Width(s.Fill), s.Align(s.Start), s.Gap(8)).Children(func() {
					ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
						for _, o := range []choice[bool]{{true, locales.AcctEnv()}, {false, locales.AcctVault()}} {
							ui.Text(o.label).Style(stRangeTab, s.When(func() bool { return useEnv.Get() == o.value }, stRangeTabActive)).OnClick(func() {
								if useEnv.Peek() == o.value {
									return
								}
								key.Set("")
								notice.Set("")
								useEnv.Set(o.value)
							})
						}
					})
					ui.Show(useEnv, func() {
						field(locales.AcctEnvName(), "MY_API_KEY", env, false)
						ui.Text(locales.AcctEnvHelp()).Style(stMuted, s.Width(s.Fill), s.LineHeight(1.4))
					}, func() {
						hint := ""
						if editing && old.EnvVar == "" {
							hint = locales.AcctKeep()
						}
						field("API Key", hint, key, true)
						ui.Text(locales.AcctVaultHelp()).Style(stMuted, s.Width(s.Fill), s.LineHeight(1.4))
					})
				})
				if len(st.host.AIAgents) > 0 {
					ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
						ui.Text(locales.AcctLinked()).Style(stInlineLink, s.TextColor(colAccent), s.Padding(4, 0), s.When(showTools, s.FontWeight(s.Semibold))).OnClick(func() { showTools.Set(!showTools.Peek()) })
						ui.Text(func() string {
							var names []string
							for _, id := range strings.Fields(agents.Get()) {
								names = append(names, friendlyAgent(id, ""))
							}
							return strings.Join(names, " · ")
						}).Style(stMuted, s.MinWidth(0), s.Grow(1), s.SingleLine(true))
					})
					ui.Show(showTools, func() {
						ui.Text(locales.AcctLinksHelp()).Style(stMuted, s.Width(s.Fill))
						ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(4)).Children(func() {
							for _, id := range st.host.AIAgents {
								ui.Text(friendlyAgent(id, "")).Style(stRangeTab, s.When(func() bool { return slices.Contains(strings.Fields(agents.Get()), id) }, stRangeTabActive)).OnClick(func() {
									list := strings.Fields(agents.Peek())
									if i := slices.Index(list, id); i >= 0 {
										list = slices.Delete(list, i, i+1)
									} else {
										list = append(list, id)
									}
									agents.Set(strings.Join(list, " "))
								})
							}
						})
					})
				}
				status()
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Wrap(true), s.Gap(6)).Children(func() {
					if editing {
						ui.Text(locales.AcctDelete()).Style(stDangerBtn).Label(locales.AcctDelete() + " · " + old.Name).OnClick(remove)
					}
					ui.Spacer()
					ui.Text(locales.AcctTest()).Style(stInlineLink).Disabled(func() bool { return !st.aiEnabled.Get() }).OnClick(func() { submit(true, false) })
					ui.Text(save).Style(stInlineLink, s.TextColor(colAccent), s.FontWeight(s.Semibold)).OnClick(func() { submit(false, false) })
				})
				if !editing {
					ui.Text(locales.AcctUnsynced()).Style(stSubtle, s.AlignSelf(s.End))
				}
			})
		})
	})
}
