package ui

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strings"

	"shihen/internal/domain"
	"shihen/internal/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var (
	colAmberPillBg = colAmber.Alpha(.15)
	colRosePillBg  = colRose.Alpha(.15)
)

type sysTabItem struct {
	ID    string
	Label string
}

func computeLabel(off domain.ResourceMask) string {
	if off&domain.CPU != 0 {
		return "GPU"
	}
	if off&domain.GPU != 0 {
		return "CPU"
	}
	return "CPU / GPU"
}

func sysTabItems(off domain.ResourceMask) []sysTabItem {
	var tabs []sysTabItem
	if domain.AppMetrics&^off != 0 {
		tabs = append(tabs, sysTabItem{SysTabOverview, locales.PerformanceOverview()})
	}
	if off&(domain.CPU|domain.GPU) != domain.CPU|domain.GPU {
		tabs = append(tabs, sysTabItem{SysTabCompute, computeLabel(off)})
	} else if off&domain.Power == 0 {
		tabs = append(tabs, sysTabItem{SysTabCompute, locales.Power()})
	} else if off&domain.Thermal == 0 {
		tabs = append(tabs, sysTabItem{SysTabCompute, locales.ThermalState()})
	}
	if off&domain.Memory == 0 {
		tabs = append(tabs, sysTabItem{SysTabMem, locales.Memory()})
	}
	if off&domain.Disk == 0 {
		tabs = append(tabs, sysTabItem{SysTabDisk, locales.Disk()})
	}
	if off&domain.Network == 0 {
		tabs = append(tabs, sysTabItem{SysTabNet, locales.Network()})
	}
	if loadMetrics&^off != 0 {
		tabs = append(tabs, sysTabItem{sysTabLoad, locales.AnomalyTitle()})
	}
	return tabs
}

func viewSystem(st *appState, off domain.ResourceMask) {
	open := ui.NewSet[string]()
	tabs := sysTabItems(off)
	if len(tabs) == 0 {
		return
	}
	active := func() string {
		id := st.sysTab.Get()
		for _, tab := range tabs {
			if tab.ID == id {
				return id
			}
		}
		return tabs[0].ID
	}
	st.watchTemperatures(off, active)
	size := ui.Current().Size()
	compactTabs := func() bool { return size.Get().Width < 880 || st.sidebarOpen.Get() && size.Get().Width < 1040 }
	ui.Column().Style(s.Width(s.Fill), s.Gap(24), s.When(narrowWindow(), s.Gap(16))).Children(func() {
		// The selected tab may have been disabled from Settings.
		st.pageToolbar(ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Wrap(true), s.Gap(8))).Children(func() {
			ui.Row().Style(s.Gap(24), s.When(compactTabs, s.Gap(14)), s.Align(s.Center), s.Wrap(true)).Children(func() {
				for _, item := range tabs {
					id := item.ID
					ui.Text(item.Label).Style(
						stMicroLabel, s.FontSize(13), s.Padding(7, 0), s.Cursor(s.CursorPointer), s.Hover(s.TextColor(colAccent)),
						s.When(compactTabs, s.FontSize(12)),
						s.BorderWidth(0, 0, 2, 0), s.BorderColor(colAccent.Alpha(0)),
						s.When(func() bool { return active() == id }, s.TextColor(colInk), s.FontWeight(s.Semibold), s.BorderColor(colAccent)),
					).Label(item.Label).OnClick(func() {
						if id == SysTabOverview {
							st.sysMode.Set(SysModeLive)
						}
						st.sysTab.Set(id)
					})
				}
			})

			ui.Show(func() bool { return active() == sysTabLoad }, func() { rangePicker(st.rangeState) })
			ui.Show(func() bool { return active() == SysTabOverview }, func() {
				ui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
					ui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.Dynamic(func() s.Attr {
						if latestSystem(st.snap.Get()) == nil {
							return s.Background(colBarIdle)
						}
						return s.Background(colTeal)
					}))
					ui.Text(func() string {
						if latestSystem(st.snap.Get()) == nil {
							return locales.WaitingForData()
						}
						return locales.LiveWindow()
					}).Style(stMuted)
				})
			})
			ui.Show(func() bool {
				return active() != sysTabLoad && active() != SysTabOverview && (active() != SysTabCompute || (domain.CPU|domain.GPU)&^off != 0)
			}, func() {
				ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
					ui.Text(locales.Live()).Style(
						stRangeTab,
						s.When(func() bool { return st.sysMode.Get() == SysModeLive }, stRangeTabActive),
					).Label(locales.LiveMode()).OnClick(func() {
						st.sysMode.Set(SysModeLive)
					})
					ui.Text(locales.History()).Style(
						stRangeTab,
						s.When(func() bool { return st.sysMode.Get() == SysModeHistory }, stRangeTabActive),
					).Label(locales.HistoryMode()).OnClick(func() {
						st.sysMode.Set(SysModeHistory)
					})
					ui.Show(func() bool { return st.sysMode.Get() == SysModeHistory }, func() {
						rangePicker(st.rangeState)
					})
				})
			})
		})

		ui.Show(func() bool {
			snap := st.systemHistory.Get()
			return active() != sysTabLoad && active() != SysTabOverview && st.sysMode.Get() == SysModeHistory && snap != nil && snap.History != nil && snap.History.PartialSystem
		}, func() {
			ui.Text(locales.RollupPartial()).Style(stMuted, s.Width(s.Fill), s.LineHeight(1.4))
		})
		ui.DynamicOn(active, func(tab string) {
			switch tab {
			case sysTabLoad:
				sysViewLoad(st, off)
			case SysTabOverview:
				sysViewOverview(st, off)
			case SysTabMem:
				sysViewMem(st, off, open)
			case SysTabDisk:
				sysViewDisk(st, off, open)
			case SysTabNet:
				sysViewNet(st, off, open)
			default:
				sysViewCompute(st, off, open)
			}
		})
	})
}

func sysViewCompute(st *appState, off domain.ResourceMask, open *ui.Set[string]) {
	cpu, gpu := off&domain.CPU == 0, off&domain.GPU == 0
	query := st.appFilter.query
	sortCol, sortDesc := st.computeSort, st.computeDesc
	expanded := ui.NewSignal(false)

	ui.Column().Style(s.Width(s.Fill), s.Gap(24)).Children(func() {
		ui.DynamicOn(st.sysMode.Get, func(mode string) {
			if mode == SysModeHistory && (cpu || gpu) {
				metricRow(func() {
					if cpu {
						kpi(locales.AvgCPU(), func() string {
							return fmtPct(historySystem(st.systemHistory.Get()).CPUPct)
						}, nil).Tooltip(locales.SystemAverageHint())
						kpi(locales.PeakCPU(), func() string {
							return fmtPct(historySystem(st.systemHistory.Get()).PeakCPU)
						}, nil).Tooltip(locales.SystemPeakHint())
					}
					if gpu {
						kpi(locales.AvgGPU(), func() string {
							return fmtPct(historySystem(st.systemHistory.Get()).GPUPct)
						}, nil).Tooltip(locales.SystemAverageHint())
					}
					if cpu {
						kpi(locales.AvgLoad(), func() string {
							v := historySystem(st.systemHistory.Get()).Load1
							if v == nil {
								return "—"
							}
							return fmt.Sprintf("%.2f", *v)
						}, nil)
					}
				})
				return
			}

			metricRow(func() {
				if cpu {
					st.chipKPI("CPU", ptCPU)
				}

				if cpu {
					kpi(locales.UserSystem(), func() string {
						pt := latestSystem(st.snap.Get())
						if pt == nil || pt.CPUUserPct == nil || pt.CPUSysPct == nil {
							return "—"
						}
						return fmt.Sprintf("%.0f%% / %.0f%%", *pt.CPUUserPct, *pt.CPUSysPct)
					}, nil)
				}

				if gpu {
					st.chipKPI("GPU", ptGPU)
				}

				if !cpu && off&domain.Thermal == 0 {
					kpi(locales.ThermalState(), func() string {
						return thermalLabel(latestSystem(st.snap.Get()))
					}, nil)
				}
				if off&domain.Power == 0 {
					ui.Column().Style(s.Width(s.Fill), s.Padding(8, 10), s.Radius(10), s.Gap(6)).Children(func() {
						ui.Text(locales.Battery()).Style(stMicroLabel)
						ui.Text(func() string {
							return formatBatteryPrimary(latestSystem(st.snap.Get()))
						}).Style(stKPIVal, s.SingleLine(true))
						ui.Dynamic(func() {
							sub, lowPower := formatBatteryDetail(latestSystem(st.snap.Get()))
							if sub == "" {
								return
							}
							col := colSubtle
							if lowPower {
								col = colAmber
							}
							ui.Text(sub).Style(stSubtle, s.TextColor(col), s.SingleLine(true)).Tooltip(sub)
						})
					})
				}
			})
		})

		if !cpu && !gpu {
			return
		}
		ui.DynamicOn(st.sysMode.Get, func(mode string) {
			if mode == SysModeHistory {
				ui.Box().Style(sectionGrid(24), s.When(!cpu || !gpu, s.Columns(s.Repeat(1, s.Fr(1))))).Children(func() {
					if cpu {
						ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
							sectionHeader(locales.CpuTrend(), nil)
							ui.Dynamic(func() {
								bars := historySystemBars(st.systemHistory.Get(), func(p domain.SystemPoint) (float64, string, bool) {
									if p.CPUPct == nil {
										return 0, "", false
									}
									return *p.CPUPct, fmtPct(p.CPUPct), true
								})
								bucketBarChart(locales.CpuHistory(), 112, bars, colAccent)
							})
						})
					}
					if gpu {
						ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
							sectionHeader(locales.GpuTrend(), nil)
							ui.Dynamic(func() {
								bars := historySystemBars(st.systemHistory.Get(), func(p domain.SystemPoint) (float64, string, bool) {
									if p.GPUPct == nil {
										return 0, "", false
									}
									return *p.GPUPct, fmtPct(p.GPUPct), true
								})
								bucketBarChart(locales.GpuHistory(), 112, bars, colTeal)
							})
						})
					}
				})
				return
			}

			ui.Box().Style(sectionGrid(24), s.When(!cpu || !gpu, s.Columns(s.Repeat(1, s.Fr(1))))).Children(func() {
				if cpu {
					ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
						sectionHeader("CPU", func() {
							ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
								curveLegendDot(locales.Total(), colAccent)
								curveLegendDot(locales.System(), colRose)
								ui.Dynamic(func() {
									if pt := latestSystem(st.snap.Get()); pt != nil && off&domain.Thermal == 0 {
										thermalPill(pt)
									}
								})
								ui.Text(func() string {
									pt := latestSystem(st.snap.Get())
									if pt == nil {
										return "—"
									}
									if pt.CPUCores > 0 && pt.Load1 != nil {
										return fmt.Sprintf(locales.CoreLoad(), pt.CPUCores, *pt.Load1)
									}
									if pt.Load1 != nil {
										return fmt.Sprintf("%s · %.2f", fmtPct(pt.CPUPct), *pt.Load1)
									}
									return fmtPct(pt.CPUPct)
								}).Style(stNumMuted)
							})
						})
						livePlot{height: s.Height(124), grid: true}.draw(st.snap, locales.CpuCurve(), cpuUsage, cpuSystem)
					})
				}

				if gpu {
					ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
						sectionHeader("GPU", func() {
							ui.Text(func() string {
								pt := latestSystem(st.snap.Get())
								if pt == nil {
									return "—"
								}
								if pt.GPUMemUsed != nil {
									return fmt.Sprintf(locales.GpuMemory(), fmtPct(pt.GPUPct), fmtBytes(*pt.GPUMemUsed))
								}
								return fmtPct(pt.GPUPct)
							}).Style(stNumMuted)
						})
						livePlot{height: s.Height(124), grid: true, fixedMax: 100}.draw(st.snap, locales.GpuCurve(), gpuUsage)
					})
				}
			})
		})

		if off&domain.ActivityMonitor != 0 {
			return
		}
		ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
			title := locales.AppCompute()
			if !cpu || !gpu {
				title = locales.ByApp(computeLabel(off))
			}
			st.rankingExpanded = expanded
			st.ranking = sectionHeader(title, func() {
				ui.Row().Style(s.Gap(12), s.Align(s.Center)).Children(func() {
					ui.Text(func() string {
						if !cpu {
							return ""
						}
						if st.sysMode.Get() == SysModeHistory {
							if !gpu {
								return ""
							}
							return locales.ComputeTime()
						}
						pt := latestSystem(st.snap.Get())
						if pt != nil && pt.CPUCores > 0 {
							return fmt.Sprintf(locales.CoreLimit(), pt.CPUCores, pt.CPUCores*100)
						}
						return locales.PerCore()
					}).Style(stSubtle, s.When(narrowWindow(), s.MaxWidth(112)))
					compactSearchField(query, locales.FilterApps(), locales.FilterCompute())
				})
			})
			st.comparison((domain.CPU | domain.GPU) &^ off)
			ui.Dynamic(func() {
				mode := st.sysMode.Get()
				q := st.appFilter.current()
				activeCol := sortCol.Get()
				if !cpu {
					activeCol = "gpu"
				} else if !gpu {
					activeCol = "cpu"
				}
				desc := sortDesc.Get()
				isExp := expanded.Get()

				apps := systemApps(st.systemFrame(mode), mode)
				if len(apps) == 0 {
					ui.Text(locales.NoUsage(computeLabel(off))).Style(stSubtle)
					return
				}
				filtered := make([]domain.AppResource, 0, len(apps))
				for _, a := range apps {
					if (off|a.Omitted)&(domain.CPU|domain.GPU) == domain.CPU|domain.GPU {
						continue
					}
					if a.Omitted&domain.CPU != 0 {
						a.CPUMS, a.CPUPct = 0, 0
					}
					if a.Omitted&domain.GPU != 0 {
						a.GPUMS, a.GPUPct = 0, 0
					}
					if !q.active() && mode == SysModeHistory && (!cpu || a.CPUMS == 0) && (!gpu || a.GPUMS == 0) {
						continue
					}
					if !q.matches(a.Name, a.AppID) {
						continue
					}
					filtered = append(filtered, a)
				}
				if len(filtered) == 0 {
					if q.active() {
						ui.Text(locales.NoMatches()).Style(stSubtle)
					} else {
						ui.Text(locales.NoUsage(computeLabel(off))).Style(stSubtle)
					}
					return
				}

				kind := domain.CPU
				if activeCol == "gpu" {
					kind = domain.GPU
				}
				slices.SortFunc(filtered, func(a, b domain.AppResource) int {
					if order := cmp.Compare(a.Omitted&kind, b.Omitted&kind); order != 0 {
						return order
					}
					var primary int
					if mode == SysModeHistory {
						if activeCol == "gpu" {
							primary = cmp.Compare(a.GPUMS, b.GPUMS)
						} else {
							primary = cmp.Compare(a.CPUMS, b.CPUMS)
						}
						if desc {
							primary = -primary
						}
						return cmp.Or(primary, cmp.Compare(b.CPUMS+b.GPUMS, a.CPUMS+a.GPUMS), cmp.Compare(a.Name, b.Name))
					}
					if activeCol == "gpu" {
						primary = cmp.Compare(a.GPUPct, b.GPUPct)
					} else {
						primary = cmp.Compare(a.CPUPct, b.CPUPct)
					}
					if desc {
						primary = -primary
					}
					return cmp.Or(primary, cmp.Compare(b.CPUPct+b.GPUPct, a.CPUPct+a.GPUPct), cmp.Compare(b.MemBytes, a.MemBytes), cmp.Compare(a.Name, b.Name))
				})

				maxVal := 0.0
				for _, a := range filtered {
					v := computeBarValue(a, mode, activeCol)
					if v > maxVal {
						maxVal = v
					}
				}
				if maxVal <= 0 {
					maxVal = 1
				}

				totalFiltered := len(filtered)
				visible := filtered
				if !isExp && len(visible) > defaultTableLimit {
					visible = visible[:defaultTableLimit]
				}
				onToggle := func(key string) { toggleSort(sortCol, sortDesc, key) }

				tracks := []s.Track{s.Fr(1), s.Fr(0.65).Max(120), s.Fixed(78)}
				if cpu && gpu {
					tracks = append(tracks, s.Fixed(78))
				}
				cols := s.Columns(s.Tracks(append(tracks, s.Fixed(56))...))
				ui.Column().Style(s.Width(s.Fill), s.Margin(0, -10, 0, -10), s.Gap(2)).Children(func() {
					ui.Box().Style(s.Width(s.Fill), cols, s.Gap(14), s.Padding(4, 10, 6, 10)).Children(func() {
						ui.Text(locales.Apps()).Style(stMicroLabel)
						ui.Text(locales.Share()).Style(stMicroLabel)
						if cpu {
							sortableColHeader("CPU", "cpu", activeCol, desc, onToggle)
						}
						if gpu {
							sortableColHeader("GPU", "gpu", activeCol, desc, onToggle)
						}
						if mode == SysModeHistory {
							ui.Text(locales.Average()).Style(stMicroLabel, s.TextAlign(s.End))
						} else {
							ui.Text(locales.Processes()).Style(stMicroLabel, s.TextAlign(s.End))
						}
					})
					barCol := colAccent
					if activeCol == "gpu" {
						barCol = colTeal
					}
					for _, a := range visible {
						pct := computeBarValue(a, mode, activeCol) * 100 / maxVal
						ui.Box().Style(
							s.Width(s.Fill), cols, s.Gap(14), s.Align(s.Center),
							s.Padding(8, 10), s.Radius(10), s.Hover(s.Background(colHover)),
						).Children(func() {
							st.systemAppName(a, open)
							if a.Omitted&kind != 0 {
								ui.Text("—").Style(stNumMuted)
							} else {
								slimBar(pct, barCol, 5)
							}
							if mode == SysModeHistory {
								cpuTime, gpuTime, average := "—", "—", "—"
								if cpu && a.Omitted&domain.CPU == 0 {
									cpuTime = fmtCPUMS(a.CPUMS)
									average = fmt.Sprintf("%.1f%%", a.CPUPct)
								}
								if a.Omitted&domain.GPU == 0 {
									if !cpu {
										average = fmt.Sprintf("%.1f%%", a.GPUPct)
									}
									gpuTime = fmtCPUMS(a.GPUMS)
								}
								if cpu {
									ui.Text(cpuTime).Style(stNum, s.TextAlign(s.End))
								}
								if gpu {
									ui.Text(gpuTime).Style(stNumMuted, s.TextAlign(s.End))
								}
								ui.Text(average).Style(stNumMuted, s.TextAlign(s.End))
							} else {
								if cpu {
									ui.Text(appComputePct(a.CPUPct, a.Omitted&domain.CPU)).Style(stNum, s.TextAlign(s.End))
								}
								if gpu {
									ui.Text(appComputePct(a.GPUPct, a.Omitted&domain.GPU)).Style(stNumMuted, s.TextAlign(s.End))
								}
								ui.Text(fmt.Sprintf("%d", a.Procs)).Style(stNumMuted, s.TextAlign(s.End))
							}
						})
						processDetails(open, a, cols, kind, off, 0)
					}
					expandToggle(totalFiltered, defaultTableLimit, isExp, expanded, locales.ShowAll())
				})
			})
		})
	})
}

func appComputePct(value float64, omitted domain.ResourceMask) string {
	if omitted != 0 {
		return "—"
	}
	return fmtPct(&value)
}

func computeBarValue(a domain.AppResource, mode, activeCol string) float64 {
	if mode == SysModeHistory {
		if activeCol == "gpu" {
			return float64(a.GPUMS)
		}
		return float64(a.CPUMS)
	}
	if activeCol == "gpu" {
		return a.GPUPct
	}
	return a.CPUPct
}

func sysViewMem(st *appState, off domain.ResourceMask, open *ui.Set[string]) {
	query := st.appFilter.query
	sortCol := ui.NewSignal("mem")
	sortDesc := ui.NewSignal(true)
	expanded := ui.NewSignal(false)

	ui.Column().Style(s.Width(s.Fill), s.Gap(24)).Children(func() {
		ui.DynamicOn(st.sysMode.Get, func(mode string) {
			if mode == SysModeHistory {
				metricRow(func() {
					kpi(locales.AvgMemory(), func() string {
						v := historySystem(st.systemHistory.Get()).MemUsed
						if v == nil {
							return "—"
						}
						return fmtBytes(*v)
					}, nil).Tooltip(locales.SystemAverageHint())
					kpi(locales.PeakMemory(), func() string {
						v := historySystem(st.systemHistory.Get()).PeakMemory
						if v == nil {
							return "—"
						}
						return fmtBytes(*v)
					}, nil).Tooltip(locales.SystemPeakHint())
					kpi(locales.AvgUsage(), func() string {
						p := historySystem(st.systemHistory.Get())
						if p.MemUsed == nil || p.MemTotal == nil || *p.MemTotal <= 0 {
							return "—"
						}
						return fmtPct(new(float64(*p.MemUsed) * 100 / float64(*p.MemTotal)))
					}, nil)
					swapKPI(locales.Swap(), func() (*int64, *int64) {
						p := historySystem(st.systemHistory.Get())
						return p.SwapUsed, p.SwapTotal
					})
				})
				return
			}

			metricRow(func() {
				kpi(locales.UsedMemory(), func() string {
					pt := latestSystem(st.snap.Get())
					if pt == nil || pt.MemUsed == nil {
						return "—"
					}
					return fmtBytes(*pt.MemUsed)
				}, nil)

				ui.DynamicOn(func() bool {
					pt := latestSystem(st.snap.Get())
					return pt != nil && pt.MemStallPct != nil
				}, func(psi bool) {
					if psi {
						kpi(locales.MemoryPSI(), func() string {
							pt := latestSystem(st.snap.Get())
							if pt == nil || pt.MemStallPct == nil {
								return "—"
							}
							return fmt.Sprintf("%.2f%%", *pt.MemStallPct)
						}, nil)
						return
					}
					kpi(locales.Pressure(), func() string {
						pt := latestSystem(st.snap.Get())
						if pt == nil || pt.MemPressure == nil {
							return "—"
						}
						switch *pt.MemPressure {
						case "normal":
							return locales.Normal()
						case "warning":
							return locales.Elevated()
						case "critical":
							return locales.Critical()
						}
						return "—"
					}, nil)

				})
				kpi(locales.CachedFiles(), func() string {
					pt := latestSystem(st.snap.Get())
					if pt == nil || pt.MemCached == nil {
						return "—"
					}
					return fmtBytes(*pt.MemCached)
				}, nil)

				swapKPI(locales.Swap(), func() (*int64, *int64) {
					pt := latestSystem(st.snap.Get())
					if pt == nil {
						return nil, nil
					}
					return pt.SwapUsed, pt.SwapTotal
				})
			})
		})

		ui.Show(func() bool { return st.sysMode.Get() == SysModeLive }, func() {
			ui.Dynamic(func() {
				pt := latestSystem(st.snap.Get())
				if pt == nil || pt.MemTotal == nil || *pt.MemTotal <= 0 || pt.MemUsed == nil {
					return
				}
				tot := float64(*pt.MemTotal)
				type segment struct {
					name  string
					size  int64
					color s.Color
				}
				var parts []segment
				if pt.MemApp != nil && pt.MemWired != nil && pt.MemCompressed != nil {
					parts = []segment{
						{locales.Apps(), *pt.MemApp, colTeal},
						{locales.Wired(), *pt.MemWired, colAccent},
						{locales.Compressed(), *pt.MemCompressed, colAmber},
					}
					if pt.MemCached != nil {
						parts = append(parts, segment{locales.Cache(), *pt.MemCached, colCyan})
					}
				} else {
					// Reclaimable cache overlaps available memory on PC systems.
					parts = []segment{
						{locales.UsedMemory(), *pt.MemUsed, colTeal},
						{locales.AvailableMemory(), *pt.MemTotal - *pt.MemUsed, colCyan},
					}
				}
				ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
					sectionHeader(locales.MemoryMix(), func() {
						st.temperature(locales.Memory())
						used := *pt.MemUsed
						ui.Text(fmt.Sprintf("%s / %s (%.0f%%)", fmtBytes(used), fmtBytes(*pt.MemTotal), float64(used)*100/tot)).Style(stNumMuted)
					})
					ui.Row().Style(
						s.Width(s.Fill),
						s.Height(14),
						s.Radius(7),
						s.Background(colTrack),
						s.Overflow(s.Clip),
						s.Gap(1),
					).Children(func() {
						left := *pt.MemTotal
						for _, part := range parts {
							if n := min(left, part.size); n > 0 {
								left -= n
								ui.Box().Style(s.Width(s.Percent(float32(float64(n)*100/tot))), s.Height(s.Fill), s.Background(part.color))
							}
						}
					})
					ui.Row().Style(s.Width(s.Fill), s.Gap(18), s.Align(s.Center), s.Wrap(true)).Children(func() {
						for _, part := range parts {
							legendItem(part.name, fmtBytes(part.size), part.color)
						}
					})
				})
			})
		})

		ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
			sectionHeader(locales.MemoryTrend(), func() {
				ui.Text(func() string {
					snap := st.systemFrame(st.sysMode.Get())
					if st.sysMode.Get() == SysModeHistory {
						p := historySystem(snap)
						if p.MemUsed == nil || p.PeakMemory == nil {
							return "—"
						}
						return fmt.Sprintf(locales.AvgPeak(), fmtBytes(*p.MemUsed), fmtBytes(*p.PeakMemory))
					}
					pt := latestSystem(snap)
					if pt == nil || pt.MemUsed == nil || pt.MemTotal == nil {
						return "—"
					}
					return fmt.Sprintf("%s / %s", fmtBytes(*pt.MemUsed), fmtBytes(*pt.MemTotal))
				}).Style(stNumMuted)
			})
			ui.DynamicOn(st.sysMode.Get, func(mode string) {
				if mode == SysModeHistory {
					ui.Dynamic(func() {
						bars := historySystemBars(st.systemHistory.Get(), func(p domain.SystemPoint) (float64, string, bool) {
							if p.MemUsed == nil || p.MemTotal == nil || *p.MemTotal <= 0 {
								return 0, "", false
							}
							pct := float64(*p.MemUsed) * 100 / float64(*p.MemTotal)
							return pct, fmt.Sprintf("%s (%.0f%%)", fmtBytes(*p.MemUsed), pct), true
						})
						bucketBarChart(locales.MemoryHistory(), 112, bars, colTeal)
					})
					return
				}
				livePlot{height: s.Height(112), grid: true, fixedMax: 100}.draw(st.snap, locales.MemoryCurve(), ramUsage)
			})
		})

		if off&domain.ActivityMonitor != 0 {
			return
		}
		ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
			st.rankingExpanded = expanded
			st.ranking = sectionHeader(locales.MemoryByApp(), func() {
				ui.Row().Style(s.Gap(12), s.Align(s.Center)).Children(func() {
					ui.Text(func() string {
						apps := systemApps(st.systemFrame(st.sysMode.Get()), st.sysMode.Get())
						n := 0
						for _, a := range apps {
							if a.Omitted&domain.Memory == 0 && a.MemBytes > 0 {
								n++
							}
						}
						if n == 0 {
							return ""
						}
						return locales.AppCount(n)
					}).Style(stNumMuted)
					compactSearchField(query, locales.FilterApps(), locales.FilterMemory())
				})
			})
			st.comparison(domain.Memory)
			ui.Text(func() string {
				if st.sysMode.Get() == SysModeHistory {
					return locales.MemoryHistoryNote()
				}
				return locales.MemoryLiveNote()
			}).Style(stSubtle)
			ui.Dynamic(func() {
				mode := st.sysMode.Get()
				snap := st.systemFrame(st.sysMode.Get())
				q := st.appFilter.current()
				activeCol := sortCol.Get()
				desc := sortDesc.Get()
				isExp := expanded.Get()

				apps := systemApps(snap, mode)
				filtered := make([]domain.AppResource, 0, len(apps))
				for _, a := range apps {
					if a.Omitted&domain.Memory != 0 || (!q.active() && a.MemBytes <= 0) {
						continue
					}
					if !q.matches(a.Name, a.AppID) {
						continue
					}
					filtered = append(filtered, a)
				}
				if len(filtered) == 0 {
					if q.active() {
						ui.Text(locales.NoMatches()).Style(stSubtle)
					} else {
						ui.Text(locales.NoMemory()).Style(stSubtle)
					}
					return
				}

				effCol := activeCol
				if mode != SysModeHistory && effCol == "peak" {
					effCol = "mem"
				}
				slices.SortFunc(filtered, func(a, b domain.AppResource) int {
					var primary int
					switch effCol {
					case "peak":
						primary = cmp.Compare(a.MemPeakBytes, b.MemPeakBytes)
					case "procs":
						primary = cmp.Compare(a.Procs, b.Procs)
					default:
						primary = cmp.Compare(a.MemBytes, b.MemBytes)
					}
					if desc {
						primary = -primary
					}
					return cmp.Or(primary, cmp.Compare(b.MemBytes, a.MemBytes), cmp.Compare(a.Name, b.Name))
				})

				var totalRAM int64
				if mode == SysModeHistory {
					if v := historySystem(snap).MemTotal; v != nil {
						totalRAM = *v
					}
				} else if pt := latestSystem(snap); pt != nil && pt.MemTotal != nil && *pt.MemTotal > 0 {
					totalRAM = *pt.MemTotal
				}

				maxMem := int64(1)
				for _, a := range filtered {
					v := a.MemBytes
					if effCol == "peak" {
						v = a.MemPeakBytes
					}
					if v > maxMem {
						maxMem = v
					}
				}

				totalFiltered := len(filtered)
				visible := filtered
				if !isExp && len(visible) > defaultTableLimit {
					visible = visible[:defaultTableLimit]
				}
				onToggle := func(key string) { toggleSort(sortCol, sortDesc, key) }

				cols := s.Columns(s.Tracks(s.Fr(1), s.Fr(0.65).Max(120), s.Fixed(92), s.Fixed(80), s.Fixed(60)))
				ui.Column().Style(s.Width(s.Fill), s.Margin(0, -10, 0, -10), s.Gap(2)).Children(func() {
					ui.Box().Style(s.Width(s.Fill), cols, s.Gap(12), s.Padding(4, 10, 6, 10)).Children(func() {
						ui.Text(locales.Apps()).Style(stMicroLabel)
						ui.Text(locales.Share()).Style(stMicroLabel)
						if mode == SysModeHistory {
							sortableColHeader(locales.AvgMemory(), "mem", effCol, desc, onToggle)
							sortableColHeader(locales.Peak(), "peak", effCol, desc, onToggle)
							ui.Text(locales.AvgShare()).Style(stMicroLabel, s.TextAlign(s.End))
						} else {
							sortableColHeader(locales.MemoryUsage(), "mem", effCol, desc, onToggle)
							ui.Text(locales.TotalShare()).Style(stMicroLabel, s.TextAlign(s.End))
							sortableColHeader(locales.Processes(), "procs", effCol, desc, onToggle)
						}
					})
					for _, a := range visible {
						barVal := a.MemBytes
						if effCol == "peak" {
							barVal = a.MemPeakBytes
						}
						barPct := float64(barVal) * 100 / float64(maxMem)
						ramPctStr := "—"
						if totalRAM > 0 {
							ramPctStr = fmt.Sprintf("%.1f%%", float64(a.MemBytes)*100/float64(totalRAM))
						}
						ui.Box().Style(
							s.Width(s.Fill), cols, s.Gap(12), s.Align(s.Center),
							s.Padding(8, 10), s.Radius(10), s.Hover(s.Background(colHover)),
						).Children(func() {
							st.systemAppName(a, open)
							slimBar(barPct, colTeal, 5)
							mem := fmtBytes(a.MemBytes)
							if a.IncludesRSS {
								mem += " RSS"
							}
							ui.Text(mem).Style(stNum, s.TextAlign(s.End))
							if mode == SysModeHistory {
								ui.Text(fmtBytes(a.MemPeakBytes)).Style(stNumMuted, s.TextAlign(s.End))
								ui.Text(ramPctStr).Style(stNumMuted, s.TextAlign(s.End))
							} else {
								ui.Text(ramPctStr).Style(stNumMuted, s.TextAlign(s.End))
								ui.Text(fmt.Sprintf("%d", a.Procs)).Style(stNumMuted, s.TextAlign(s.End))
							}
						})
						processDetails(open, a, cols, domain.Memory, off, totalRAM)
					}
					expandToggle(totalFiltered, defaultTableLimit, isExp, expanded, locales.ShowAll())
				})
			})
		})
	})
}

func sysViewDisk(st *appState, off domain.ResourceMask, open *ui.Set[string]) {
	query := st.appFilter.query
	sortCol := ui.NewSignal("total")
	sortDesc := ui.NewSignal(true)
	expanded := ui.NewSignal(false)

	ui.Column().Style(s.Width(s.Fill), s.Gap(24)).Children(func() {
		point := func() *domain.SystemPoint {
			if st.sysMode.Get() == SysModeHistory {
				return historySystem(st.systemHistory.Get())
			}
			return latestSystem(st.snap.Get())
		}
		ui.Show(func() bool { return st.sysMode.Get() == SysModeLive }, func() { drivePanel(st) })
		ui.DynamicOn(st.sysMode.Get, func(mode string) {
			used, available, read, write := locales.SpaceUsed(), locales.SpaceAvailable(), locales.Read(), locales.Write()
			if mode == SysModeHistory {
				used, available = locales.AvgDiskUsed(), locales.AvgDiskFree()
				read, write = locales.AppReads(), locales.AppWrites()
			}
			metricRow(func() {
				kpi(used, func() string {
					pt := point()
					if pt == nil || pt.DiskUsed == nil {
						return "—"
					}
					return fmtDiskBytes(*pt.DiskUsed)
				}, nil)
				kpi(available, func() string {
					pt := point()
					if pt == nil || pt.DiskUsed == nil || pt.DiskTotal == nil || *pt.DiskTotal < *pt.DiskUsed {
						return "—"
					}
					return fmtDiskBytes(*pt.DiskTotal - *pt.DiskUsed)
				}, nil)
				kpi(read, func() string {
					if mode == SysModeHistory {
						return historyBytes(st, domain.Disk, func(a domain.AppResource) int64 { return a.DiskReadBytes })
					}
					pt := point()
					if pt == nil {
						return "—"
					}
					return fmtRateBPS(pt.ReadBPS)
				}, nil)
				kpi(write, func() string {
					if mode == SysModeHistory {
						return historyBytes(st, domain.Disk, func(a domain.AppResource) int64 { return a.DiskWriteBytes })
					}
					pt := point()
					if pt == nil {
						return "—"
					}
					return fmtRateBPS(pt.WriteBPS)
				}, nil)
			})
		})

		ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
			sectionHeader(locales.DiskIO(), func() {
				ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
					ui.Show(func() bool { return st.sysMode.Get() == SysModeLive }, func() {
						ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
							curveLegendDot(locales.ReadShort(), colAccent)
							curveLegendDot(locales.WriteShort(), colRose)
						})
					})
					ui.Text(func() string {
						if st.sysMode.Get() == SysModeHistory {
							p := historySystem(st.systemHistory.Get())
							r, w := p.ReadBPS, p.WriteBPS
							if r == nil && w == nil {
								return "—"
							}
							return fmt.Sprintf(locales.AvgIO(), fmtRateBPS(r), fmtRateBPS(w))
						}
						pt := latestSystem(st.snap.Get())
						if pt == nil {
							return "—"
						}
						return fmt.Sprintf("R %s   W %s", fmtRateBPS(pt.ReadBPS), fmtRateBPS(pt.WriteBPS))
					}).Style(stNumMuted)
				})
			})
			ui.DynamicOn(st.sysMode.Get, func(mode string) {
				if mode == SysModeHistory {
					ui.Dynamic(func() {
						bars := historySystemBars(st.systemHistory.Get(), func(p domain.SystemPoint) (float64, string, bool) {
							if p.ReadBPS == nil && p.WriteBPS == nil {
								return 0, "", false
							}
							var r, w float64
							if p.ReadBPS != nil {
								r = *p.ReadBPS
							}
							if p.WriteBPS != nil {
								w = *p.WriteBPS
							}
							tot := r + w
							return tot, fmt.Sprintf("R %s · W %s", fmtRateBPS(p.ReadBPS), fmtRateBPS(p.WriteBPS)), true
						})
						bucketBarChart(locales.DiskHistory(), 112, bars, colRose)
					})
					return
				}
				livePlot{height: s.Height(124), grid: true}.draw(st.snap, locales.DiskCurve(), diskRead, diskWrite)
			})
			ui.Show(func() bool { return st.sysMode.Get() == SysModeHistory }, func() {
				inlineMeter(locales.StorageSpace(), func() float64 {
					pt := point()
					if pt == nil || pt.DiskUsed == nil || pt.DiskTotal == nil || *pt.DiskTotal <= 0 {
						return 0
					}
					return math.Min(100, float64(*pt.DiskUsed)*100/float64(*pt.DiskTotal))
				}, &ui.MeterLevels{Warning: 80, Critical: 92, NormalColor: colAccent, WarningColor: colAmber, CriticalColor: colRose})
			})
		})

		if off&domain.ActivityMonitor != 0 {
			return
		}
		ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
			st.rankingExpanded = expanded
			st.ranking = sectionHeader(locales.DiskByApp(), func() {
				compactSearchField(query, locales.FilterApps(), locales.FilterDisk())
			})
			st.comparison(domain.Disk)
			ui.Text(func() string { return processTotalsHint(st.sysMode.Get()) }).Style(stSubtle, s.Width(s.Fill))
			ui.Dynamic(func() {
				mode := st.sysMode.Get()
				q := st.appFilter.current()
				activeCol := sortCol.Get()
				desc := sortDesc.Get()
				isExp := expanded.Get()

				apps := systemApps(st.systemFrame(mode), mode)
				filtered := make([]domain.AppResource, 0, len(apps))
				for _, a := range apps {
					if a.Omitted&domain.Disk != 0 {
						continue
					}
					if mode == SysModeHistory {
						if !q.active() && a.DiskReadBytes+a.DiskWriteBytes <= 0 {
							continue
						}
					} else {
						if !q.active() && a.DiskReadBPS+a.DiskWriteBPS <= 0 && a.DiskReadTotal+a.DiskWriteTotal <= 0 {
							continue
						}
					}
					if !q.matches(a.Name, a.AppID) {
						continue
					}
					filtered = append(filtered, a)
				}
				if len(filtered) == 0 {
					if q.active() {
						ui.Text(locales.NoMatches()).Style(stSubtle)
					} else {
						ui.Text(locales.NoDisk()).Style(stSubtle)
					}
					return
				}

				effCol := activeCol
				if mode != SysModeHistory && effCol == "total" {
					effCol = "rate"
				} else if mode == SysModeHistory && effCol == "rate" {
					effCol = "total"
				}

				slices.SortFunc(filtered, func(a, b domain.AppResource) int {
					var primary int
					if mode == SysModeHistory {
						switch effCol {
						case "read":
							primary = cmp.Compare(a.DiskReadBytes, b.DiskReadBytes)
						case "write":
							primary = cmp.Compare(a.DiskWriteBytes, b.DiskWriteBytes)
						default:
							primary = cmp.Compare(a.DiskReadBytes+a.DiskWriteBytes, b.DiskReadBytes+b.DiskWriteBytes)
						}
						if desc {
							primary = -primary
						}
						return cmp.Or(primary, cmp.Compare(b.DiskReadBytes+b.DiskWriteBytes, a.DiskReadBytes+a.DiskWriteBytes), cmp.Compare(a.Name, b.Name))
					}
					switch effCol {
					case "read":
						primary = cmp.Or(cmp.Compare(a.DiskReadTotal, b.DiskReadTotal), cmp.Compare(a.DiskReadBPS, b.DiskReadBPS))
					case "write":
						primary = cmp.Or(cmp.Compare(a.DiskWriteTotal, b.DiskWriteTotal), cmp.Compare(a.DiskWriteBPS, b.DiskWriteBPS))
					default:
						primary = cmp.Or(
							cmp.Compare(a.DiskReadBPS+a.DiskWriteBPS, b.DiskReadBPS+b.DiskWriteBPS),
							cmp.Compare(a.DiskReadTotal+a.DiskWriteTotal, b.DiskReadTotal+b.DiskWriteTotal),
						)
					}
					if desc {
						primary = -primary
					}
					return cmp.Or(
						primary,
						cmp.Compare(b.DiskReadTotal+b.DiskWriteTotal, a.DiskReadTotal+a.DiskWriteTotal),
						cmp.Compare(a.Name, b.Name),
					)
				})

				maxVal := 0.0
				for _, a := range filtered {
					v := diskBarValue(a, mode, effCol)
					if v > maxVal {
						maxVal = v
					}
				}
				if maxVal <= 0 {
					maxVal = 1
				}

				totalFiltered := len(filtered)
				visible := filtered
				if !isExp && len(visible) > defaultTableLimit {
					visible = visible[:defaultTableLimit]
				}
				onToggle := func(key string) { toggleSort(sortCol, sortDesc, key) }

				cols := s.Columns(s.Tracks(s.Fr(1), s.Fr(0.65).Max(104), s.Fixed(96), s.Fixed(86), s.Fixed(86)))
				ui.Column().Style(s.Width(s.Fill), s.Margin(0, -10, 0, -10), s.Gap(2)).Children(func() {
					ui.Box().Style(s.Width(s.Fill), cols, s.Gap(12), s.Padding(4, 10, 6, 10)).Children(func() {
						ui.Text(locales.Apps()).Style(stMicroLabel)
						ui.Text(locales.Share()).Style(stMicroLabel)
						if mode == SysModeHistory {
							sortableColHeader(locales.Read(), "read", effCol, desc, onToggle)
							sortableColHeader(locales.Write(), "write", effCol, desc, onToggle)
							sortableColHeader(locales.Combined(), "total", effCol, desc, onToggle)
						} else {
							sortableColHeader(locales.LiveRate(), "rate", effCol, desc, onToggle)
							sortableColHeader(locales.Read(), "read", effCol, desc, onToggle)
							sortableColHeader(locales.Write(), "write", effCol, desc, onToggle)
						}
					})
					barCol := colRose
					if effCol == "read" {
						barCol = colAccent
					}
					for _, a := range visible {
						pct := diskBarValue(a, mode, effCol) * 100 / maxVal
						ui.Box().Style(
							s.Width(s.Fill), cols, s.Gap(12), s.Align(s.Center),
							s.Padding(8, 10), s.Radius(10), s.Hover(s.Background(colHover)),
						).Children(func() {
							st.systemAppName(a, open)
							slimBar(pct, barCol, 5)
							if mode == SysModeHistory {
								ui.Text(fmtBytes(a.DiskReadBytes)).Style(stNum, s.TextAlign(s.End))
								ui.Text(fmtBytes(a.DiskWriteBytes)).Style(stNumMuted, s.TextAlign(s.End))
								ui.Text(fmtBytes(a.DiskReadBytes+a.DiskWriteBytes)).Style(stNumMuted, s.TextAlign(s.End))
							} else {
								rate := a.DiskReadBPS + a.DiskWriteBPS
								rateStr := "—"
								if rate > 0 {
									rateStr = fmtRateBPS(&rate)
								}
								ui.Text(rateStr).Style(stNum, s.TextAlign(s.End))
								ui.Text(fmtBytes(a.DiskReadTotal)).Style(stNumMuted, s.TextAlign(s.End))
								ui.Text(fmtBytes(a.DiskWriteTotal)).Style(stNumMuted, s.TextAlign(s.End))
							}
						})
						processDetails(open, a, cols, domain.Disk, off, 0)
					}
					expandToggle(totalFiltered, defaultTableLimit, isExp, expanded, locales.ShowAll())
				})
			})
		})
	})
}

func diskBarValue(a domain.AppResource, mode, effCol string) float64 {
	if mode == SysModeHistory {
		switch effCol {
		case "read":
			return float64(a.DiskReadBytes)
		case "write":
			return float64(a.DiskWriteBytes)
		default:
			return float64(a.DiskReadBytes + a.DiskWriteBytes)
		}
	}
	switch effCol {
	case "read":
		return float64(a.DiskReadTotal)
	case "write":
		return float64(a.DiskWriteTotal)
	default:
		return a.DiskReadBPS + a.DiskWriteBPS
	}
}

func hasAppTraffic(a domain.AppResource, mode string) bool {
	if mode == SysModeHistory {
		return a.NetRxBytes+a.NetTxBytes > 0
	}
	return a.NetRxBPS+a.NetTxBPS > 0 || a.NetRxTotal+a.NetTxTotal > 0
}

func connectedAppCount(apps []domain.AppResource, mode string) (int, bool) {
	n := 0
	measured := false
	for _, a := range apps {
		if a.Omitted&domain.Network != 0 {
			continue
		}
		measured = true
		if mode == SysModeHistory && hasAppTraffic(a, mode) || mode == SysModeLive && a.NetRxBPS+a.NetTxBPS > 0 {
			n++
		}
	}
	return n, measured
}

func sysViewNet(st *appState, off domain.ResourceMask, open *ui.Set[string]) {
	query := st.appFilter.query
	sortCol := ui.NewSignal("total")
	sortDesc := ui.NewSignal(true)
	expanded := ui.NewSignal(false)

	ui.Column().Style(s.Width(s.Fill), s.Gap(24)).Children(func() {
		ui.DynamicOn(st.sysMode.Get, func(mode string) {
			hasApps := off&domain.ActivityMonitor == 0 && appResourceKinds()&domain.Network != 0
			if mode == SysModeHistory && !hasApps {
				return
			}
			download, upload, total, active := locales.Download(), locales.Upload(), locales.Combined(), locales.TrafficNow()
			if mode == SysModeHistory {
				download, upload, total = locales.AppDownloads(), locales.AppUploads(), locales.AppTraffic()
				active = locales.AppsWithTraffic()
			}
			metricRow(func() {
				kpi(download, func() string {
					if mode == SysModeHistory {
						return historyBytes(st, domain.Network, func(a domain.AppResource) int64 { return a.NetRxBytes })
					}
					pt := latestSystem(st.snap.Get())
					if pt == nil {
						return "—"
					}
					return fmtRateBPS(pt.RxBPS)
				}, nil)
				kpi(upload, func() string {
					if mode == SysModeHistory {
						return historyBytes(st, domain.Network, func(a domain.AppResource) int64 { return a.NetTxBytes })
					}
					pt := latestSystem(st.snap.Get())
					if pt == nil {
						return "—"
					}
					return fmtRateBPS(pt.TxBPS)
				}, nil)
				kpi(total, func() string {
					if mode == SysModeHistory {
						return historyBytes(st, domain.Network, func(a domain.AppResource) int64 { return a.NetRxBytes + a.NetTxBytes })
					}
					pt := latestSystem(st.snap.Get())
					if pt == nil || pt.RxBPS == nil || pt.TxBPS == nil {
						return "—"
					}
					return fmtRateBPS(new(*pt.RxBPS + *pt.TxBPS))
				}, nil)
				if !hasApps {
					return
				}
				kpi(active, func() string {
					n, measured := connectedAppCount(systemApps(st.systemFrame(mode), mode), mode)
					if !measured {
						return "—"
					}
					return fmt.Sprintf("%d", n)
				}, nil)
			})
		})

		ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
			sectionHeader(locales.Throughput(), func() {
				ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
					ui.Show(func() bool { return st.sysMode.Get() == SysModeLive }, func() {
						ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
							curveLegendDot(locales.Download(), colCyan)
							curveLegendDot(locales.Upload(), colAmber)
						})
					})
					ui.Text(func() string {
						if st.sysMode.Get() == SysModeHistory {
							p := historySystem(st.systemHistory.Get())
							rx, tx := p.RxBPS, p.TxBPS
							if rx == nil && tx == nil {
								return "—"
							}
							return fmt.Sprintf(locales.AvgThroughput(), fmtRateBPS(rx), fmtRateBPS(tx))
						}
						pt := latestSystem(st.snap.Get())
						if pt == nil {
							return "—"
						}
						return fmt.Sprintf("↓ %s   ↑ %s", fmtRateBPS(pt.RxBPS), fmtRateBPS(pt.TxBPS))
					}).Style(stNumMuted)
				})
			})
			ui.DynamicOn(st.sysMode.Get, func(mode string) {
				if mode == SysModeHistory {
					ui.Dynamic(func() {
						bars := historySystemBars(st.systemHistory.Get(), func(p domain.SystemPoint) (float64, string, bool) {
							if p.RxBPS == nil && p.TxBPS == nil {
								return 0, "", false
							}
							var rx, tx float64
							if p.RxBPS != nil {
								rx = *p.RxBPS
							}
							if p.TxBPS != nil {
								tx = *p.TxBPS
							}
							return rx + tx, fmt.Sprintf("↓ %s · ↑ %s", fmtRateBPS(p.RxBPS), fmtRateBPS(p.TxBPS)), true
						})
						bucketBarChart(locales.NetHistory(), 112, bars, colCyan)
					})
					return
				}
				livePlot{height: s.Height(124), grid: true}.draw(st.snap, locales.NetCurve(), netDown, netUp)
			})
		})

		if off&domain.ActivityMonitor != 0 {
			return
		}
		if appResourceKinds()&domain.Network == 0 {
			ui.Text(locales.AppNetworkUnavailable()).Style(stMuted, s.Width(s.Fill))
			return
		}
		ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
			st.rankingExpanded = expanded
			st.ranking = sectionHeader(locales.NetByApp(), func() {
				compactSearchField(query, locales.FilterApps(), locales.FilterNetwork())
			})
			st.comparison(domain.Network)
			ui.Text(func() string { return processTotalsHint(st.sysMode.Get()) }).Style(stSubtle, s.Width(s.Fill))
			ui.Dynamic(func() {
				mode := st.sysMode.Get()
				q := st.appFilter.current()
				activeCol := sortCol.Get()
				desc := sortDesc.Get()
				isExp := expanded.Get()

				apps := systemApps(st.systemFrame(mode), mode)
				filtered := make([]domain.AppResource, 0, len(apps))
				for _, a := range apps {
					if a.Omitted&domain.Network != 0 || (!q.active() && !hasAppTraffic(a, mode)) || !q.matches(a.Name, a.AppID) {
						continue
					}
					filtered = append(filtered, a)
				}
				if len(filtered) == 0 {
					if _, measured := connectedAppCount(apps, mode); !measured {
						ui.Text(locales.NoUsage(locales.Network())).Style(stSubtle)
					} else if q.active() {
						ui.Text(locales.NoMatches()).Style(stSubtle)
					} else {
						ui.Text(locales.NoTraffic()).Style(stSubtle)
					}
					return
				}

				effCol := activeCol
				if mode != SysModeHistory && effCol == "total" {
					effCol = "rate"
				} else if mode == SysModeHistory && effCol == "rate" {
					effCol = "total"
				}

				slices.SortFunc(filtered, func(a, b domain.AppResource) int {
					var primary int
					if mode == SysModeHistory {
						switch effCol {
						case "rx":
							primary = cmp.Compare(a.NetRxBytes, b.NetRxBytes)
						case "tx":
							primary = cmp.Compare(a.NetTxBytes, b.NetTxBytes)
						default:
							primary = cmp.Compare(a.NetRxBytes+a.NetTxBytes, b.NetRxBytes+b.NetTxBytes)
						}
						if desc {
							primary = -primary
						}
						return cmp.Or(primary, cmp.Compare(b.NetRxBytes+b.NetTxBytes, a.NetRxBytes+a.NetTxBytes), cmp.Compare(a.Name, b.Name))
					}
					switch effCol {
					case "rx":
						primary = cmp.Or(cmp.Compare(a.NetRxTotal, b.NetRxTotal), cmp.Compare(a.NetRxBPS, b.NetRxBPS))
					case "tx":
						primary = cmp.Or(cmp.Compare(a.NetTxTotal, b.NetTxTotal), cmp.Compare(a.NetTxBPS, b.NetTxBPS))
					default:
						primary = cmp.Or(
							cmp.Compare(a.NetRxBPS+a.NetTxBPS, b.NetRxBPS+b.NetTxBPS),
							cmp.Compare(a.NetRxTotal+a.NetTxTotal, b.NetRxTotal+b.NetTxTotal),
						)
					}
					if desc {
						primary = -primary
					}
					return cmp.Or(
						primary,
						cmp.Compare(b.NetRxTotal+b.NetTxTotal, a.NetRxTotal+a.NetTxTotal),
						cmp.Compare(a.Name, b.Name),
					)
				})

				maxVal := 0.0
				for _, a := range filtered {
					v := netBarValue(a, mode, effCol)
					if v > maxVal {
						maxVal = v
					}
				}
				if maxVal <= 0 {
					maxVal = 1
				}

				totalFiltered := len(filtered)
				visible := filtered
				if !isExp && len(visible) > defaultTableLimit {
					visible = visible[:defaultTableLimit]
				}
				onToggle := func(key string) { toggleSort(sortCol, sortDesc, key) }

				cols := s.Columns(s.Tracks(s.Fr(1), s.Fr(0.65).Max(104), s.Fixed(96), s.Fixed(86), s.Fixed(86)))
				ui.Column().Style(s.Width(s.Fill), s.Margin(0, -10, 0, -10), s.Gap(2)).Children(func() {
					ui.Box().Style(s.Width(s.Fill), cols, s.Gap(12), s.Padding(4, 10, 6, 10)).Children(func() {
						ui.Text(locales.Apps()).Style(stMicroLabel)
						ui.Text(locales.Share()).Style(stMicroLabel)
						if mode == SysModeHistory {
							sortableColHeader(locales.Download(), "rx", effCol, desc, onToggle)
							sortableColHeader(locales.Upload(), "tx", effCol, desc, onToggle)
							sortableColHeader(locales.Combined(), "total", effCol, desc, onToggle)
						} else {
							sortableColHeader(locales.LiveRate(), "rate", effCol, desc, onToggle)
							sortableColHeader(locales.Download(), "rx", effCol, desc, onToggle)
							sortableColHeader(locales.Upload(), "tx", effCol, desc, onToggle)
						}
					})
					barCol := colCyan
					if effCol == "tx" {
						barCol = colAmber
					}
					for _, a := range visible {
						pct := netBarValue(a, mode, effCol) * 100 / maxVal
						ui.Box().Style(
							s.Width(s.Fill), cols, s.Gap(12), s.Align(s.Center),
							s.Padding(8, 10), s.Radius(10), s.Hover(s.Background(colHover)),
						).Children(func() {
							st.systemAppName(a, open)
							slimBar(pct, barCol, 5)
							if mode == SysModeHistory {
								ui.Text(fmtBytes(a.NetRxBytes)).Style(stNum, s.TextAlign(s.End))
								ui.Text(fmtBytes(a.NetTxBytes)).Style(stNumMuted, s.TextAlign(s.End))
								ui.Text(fmtBytes(a.NetRxBytes+a.NetTxBytes)).Style(stNumMuted, s.TextAlign(s.End))
							} else {
								rate := a.NetRxBPS + a.NetTxBPS
								rateStr := "—"
								if rate > 0 {
									rateStr = fmtRateBPS(&rate)
								}
								ui.Text(rateStr).Style(stNum, s.TextAlign(s.End))
								ui.Text(fmtBytes(a.NetRxTotal)).Style(stNumMuted, s.TextAlign(s.End))
								ui.Text(fmtBytes(a.NetTxTotal)).Style(stNumMuted, s.TextAlign(s.End))
							}
						})
						processDetails(open, a, cols, domain.Network, off, 0)
					}
					expandToggle(totalFiltered, defaultTableLimit, isExp, expanded, locales.ShowAll())
				})
			})
		})
	})
}

func netBarValue(a domain.AppResource, mode, effCol string) float64 {
	if mode == SysModeHistory {
		switch effCol {
		case "rx":
			return float64(a.NetRxBytes)
		case "tx":
			return float64(a.NetTxBytes)
		default:
			return float64(a.NetRxBytes + a.NetTxBytes)
		}
	}
	switch effCol {
	case "rx":
		return float64(a.NetRxTotal)
	case "tx":
		return float64(a.NetTxTotal)
	default:
		return a.NetRxBPS + a.NetTxBPS
	}
}

func (st *appState) systemAppName(a domain.AppResource, open *ui.Set[string]) {
	name := a.Name
	// macOS background helpers often expose a reverse-DNS identifier.
	if prefix, rest, ok := strings.Cut(name, "."); ok && (prefix == "com" || prefix == "org" || prefix == "io" || prefix == "net") {
		if _, helper, ok := strings.Cut(rest, "."); ok && helper != "" {
			name = helper
		}
	}
	detail := a.Name
	if a.AppID != "" && !resourceID(a.AppID) && a.AppID != a.Name {
		detail += " · " + a.AppID
	}
	if a.Processes == nil {
		st.appFilter.name(name, detail, comparedApp{id: a.AppID, name: a.Name})
		return
	}
	ui.Row().Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(3), s.Align(s.Center)).Children(func() {
		processToggle(open, a)
		st.appFilter.name(name, detail, comparedApp{id: a.AppID, name: a.Name})
	})
}

func swapKPI(label string, values func() (*int64, *int64)) {
	ui.Column().Style(s.Width(s.Fill), s.Padding(8, 10), s.Radius(10), s.Gap(6)).Children(func() {
		ui.Text(label).Style(stMicroLabel)
		ui.Dynamic(func() {
			used, total := values()
			if used == nil {
				ui.Text("—").Style(stKPIVal)
				return
			}
			ui.Row().Style(s.Align(s.Baseline), s.Gap(5)).Children(func() {
				ui.Text(fmtBytes(*used)).Style(stKPIVal)
				if total != nil && *total > 0 {
					ui.Text("/ " + fmtBytes(*total)).Style(stNumMuted)
				}
			})
		})
	})
}

func formatBatteryPrimary(pt *domain.SystemPoint) string {
	if pt == nil {
		return "—"
	}
	if pt.BatteryPct != nil {
		if pt.Charging != nil && *pt.Charging {
			return fmt.Sprintf("%.0f%% ⚡", *pt.BatteryPct)
		}
		return fmt.Sprintf("%.0f%%", *pt.BatteryPct)
	}
	if pt.OnAC != nil && *pt.OnAC {
		return "AC"
	}
	return "—"
}

func formatBatteryDetail(pt *domain.SystemPoint) (string, bool) {
	if pt == nil {
		return "", false
	}
	charging := pt.Charging != nil && *pt.Charging
	onAC := pt.OnAC != nil && *pt.OnAC
	lowPower := pt.LowPower != nil && *pt.LowPower

	var parts []string
	if pt.BatteryMin != nil && *pt.BatteryMin > 0 {
		if charging {
			parts = append(parts, locales.TimeToFull(fmtBatteryMin(*pt.BatteryMin)))
		} else {
			parts = append(parts, fmtBatteryMin(*pt.BatteryMin))
		}
	} else if charging {
		parts = append(parts, locales.Charging())
	} else if onAC && pt.BatteryPct != nil {
		parts = append(parts, locales.PluggedIn())
	}
	if lowPower {
		parts = append(parts, locales.LowPower())
	}
	return strings.Join(parts, " · "), lowPower
}

func fmtBatteryMin(mins int) string {
	h := mins / 60
	m := mins % 60
	if h > 0 && m > 0 {
		return fmt.Sprintf("%dh%02dm", h, m)
	}
	if h > 0 {
		return fmt.Sprintf("%dh", h)
	}
	return fmt.Sprintf("%dm", m)
}

func thermalLabel(pt *domain.SystemPoint) string {
	if pt == nil || pt.Thermal == nil {
		return "—"
	}
	switch *pt.Thermal {
	case "nominal":
		return locales.Normal()
	case "fair":
		return locales.Warm()
	case "serious":
		return locales.Hot()
	case "critical":
		return locales.Overheating()
	}
	return "—"
}

func thermalPill(pt *domain.SystemPoint) {
	if pt.Thermal == nil || *pt.Thermal == "nominal" {
		return
	}
	fg, bg := colRose, colRosePillBg
	if *pt.Thermal == "fair" {
		fg, bg = colAmber, colAmberPillBg
	}
	ui.Text(thermalLabel(pt)).Style(
		s.FontSize(11),
		s.FontWeight(s.Semibold),
		s.TextColor(fg),
		s.Background(bg),
		s.Padding(2, 7),
		s.Radius(6),
		s.NoWrap(true),
	)
}

func curveLegendDot(label string, col s.Color) {
	ui.Row().Style(s.Gap(5), s.Align(s.Center)).Children(func() {
		ui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.Background(col))
		ui.Text(label).Style(stSubtle, s.NoWrap(true))
	})
}

func historyBytes(st *appState, kind domain.ResourceMask, value func(domain.AppResource) int64) string {
	if st.disabled()&domain.ActivityMonitor != 0 {
		return "—"
	}
	var sum int64
	recorded := false
	for _, a := range systemApps(st.systemHistory.Get(), SysModeHistory) {
		if a.Omitted&kind == 0 {
			sum += value(a)
			recorded = true
		}
	}
	if !recorded {
		return "—"
	}
	return fmtBytes(sum)
}

func (st *appState) systemFrame(mode string) *domain.Snapshot {
	if mode == SysModeHistory {
		return st.systemHistory.Get()
	}
	return st.snap.Get()
}

func systemApps(snap *domain.Snapshot, mode string) []domain.AppResource {
	if snap == nil {
		return nil
	}
	if mode == SysModeHistory {
		if snap.History == nil {
			return nil
		}
		return snap.History.SysApps
	}
	return snap.LiveApps
}

func historySystem(snap *domain.Snapshot) *domain.SystemPoint {
	if snap == nil || snap.History == nil || snap.History.System == nil {
		return &domain.SystemPoint{}
	}
	return snap.History.System
}

func historySystemBars(snap *domain.Snapshot, ext func(domain.SystemPoint) (float64, string, bool)) []barDatum {
	if snap == nil || snap.History == nil {
		return nil
	}
	h := snap.History
	useDays := h.Window.ToMS-h.Window.FromMS > 36*3600_000 && len(h.Days) > 0
	src := h.Hours
	if useDays {
		src = h.Days
	}
	bars := make([]barDatum, 0, len(src))
	for _, b := range src {
		lbl := formatAxisHour(b.StartMS, useDays)
		if b.System == nil {
			bars = append(bars, barDatum{Label: lbl})
			continue
		}
		v, tipVal, ok := ext(*b.System)
		bars = append(bars, barDatum{
			Label:   lbl,
			Value:   v,
			HasData: ok,
			Tip:     fmt.Sprintf("%s · %s", lbl, tipVal),
		})
	}
	return bars
}

func fmtCPUMS(ms int64) string {
	if ms <= 0 {
		return "0s"
	}
	if ms < 1000 {
		return fmt.Sprintf("%.1fs", float64(ms)/1000)
	}
	return fmtDurationMS(ms)
}

func inlineMeter(title string, val func() float64, levels *ui.MeterLevels) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Baseline)).Children(func() {
			ui.Text(title).Style(stMuted)
			ui.Spacer()
			ui.Text(func() string { return fmt.Sprintf("%.0f%%", val()) }).Style(stNum)
		})
		ui.Meter(val, 0, 100, levels).
			Style(s.Width(s.Fill), s.Height(6), s.Background(colTrack)).
			Label(title)
	})
}

func processTotalsHint(mode string) string {
	if mode == SysModeHistory {
		return locales.AppTotalsHint()
	}
	return locales.ProcessTotalsHint()
}
