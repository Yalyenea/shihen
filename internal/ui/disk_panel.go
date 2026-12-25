package ui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"shihen/internal/diskinfo"
	"shihen/internal/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type driveReading struct {
	diskinfo.Health
	at time.Time
}

func driveFolders() []string {
	home, _ := os.UserHomeDir()
	var dirs []string
	switch runtime.GOOS {
	case "darwin":
		dirs = []string{"/Applications", "/System/Applications", "~/Applications", "~/Library/Application Support", "~/Library/Caches", "~/Downloads", "~", "/System/Volumes/Data"}
	case "windows":
		for _, key := range []string{"ProgramFiles", "ProgramFiles(x86)", "LOCALAPPDATA", "APPDATA", "ProgramData"} {
			if path := os.Getenv(key); path != "" {
				dirs = append(dirs, path)
			}
		}
		if len(dirs) == 0 {
			dirs = append(dirs, `C:\Program Files`)
		}
		dirs = append(dirs, "~/Downloads", "~")
	default:
		dirs = []string{"/usr", "/opt", "/usr/local", "/var/lib/flatpak", "/var/lib/snapd", "/var/cache", "~/.local/share", "~/.cache", "~/Downloads", "~", "/"}
	}
	var paths []string
	for _, dir := range dirs {
		if strings.HasPrefix(dir, "~") {
			if home == "" {
				continue
			}
			dir = filepath.Join(home, strings.TrimPrefix(dir, "~"))
		}
		paths = append(paths, dir)
	}
	return paths
}

type diskScan struct {
	path     string
	root     *diskinfo.Node
	err      error
	progress diskinfo.Progress
	at       time.Time
}

func drivePanel(st *appState) {
	dirs := driveFolders()
	reading := ui.NewSignal(st.drive)
	loading := ui.NewSignal(false)
	ctx, cancel := context.WithCancel(context.Background())
	refresh := func() {
		if loading.Peek() {
			return
		}
		loading.Set(true)
		go func() {
			h := diskinfo.ReadHealth(ctx)
			st.post(func() {
				if ctx.Err() != nil {
					return
				}
				st.drive = driveReading{h, time.Now()}
				reading.Set(st.drive)
				loading.Set(false)
			})
		}()
	}
	if time.Since(st.drive.at) > 5*time.Minute {
		refresh()
	}
	scan := ui.NewSignal[*diskScan](nil)
	progress := ui.NewSignal(diskinfo.Progress{})
	// Keep one completed scan until the user leaves the live disk tab.
	var cached *diskScan
	var stop context.CancelFunc
	cancelScan := func() {
		if stop != nil {
			stop()
			stop = nil
		}
		scan.Set(nil)
	}
	ui.OnCleanup(cancel)
	start := func(path string) {
		if cached != nil && path == cached.path && scan.Peek() == nil {
			scan.Set(cached)
			return
		}
		if stop != nil {
			return
		}
		cached = nil
		job, done := context.WithCancel(ctx)
		stop = done
		progress.Set(diskinfo.Progress{})
		scan.Set(&diskScan{path: path})
		go func() {
			var err error
			if path == "" {
				path, err = st.host.PickDiskFolder()
			}
			var root *diskinfo.Node
			var result diskinfo.Progress
			if err == nil && path != "" {
				root, result, err = diskinfo.Scan(job, path, func(p diskinfo.Progress) {
					st.post(func() {
						if job.Err() == nil {
							progress.Set(p)
						}
					})
				})
			}
			st.post(func() {
				if job.Err() != nil {
					return
				}
				done()
				stop = nil
				if err == nil && path == "" {
					scan.Set(nil)
					return
				}
				next := &diskScan{path, root, err, result, time.Now()}
				if err == nil {
					cached = next
				}
				scan.Set(next)
			})
		}()
	}
	apps := func() { start(dirs[0]) }
	st.section().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		ui.DynamicOn(scan.Get, func(result *diskScan) {
			busy := result != nil && result.at.IsZero()
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6), s.Wrap(true)).Children(func() {
				if result == nil {
					ui.Icon(icoDrive).Style(s.Width(21), s.Height(21), s.TextColor(colAccent))
					ui.Text(locales.DriveHealth()).Style(stSecTitle, s.FontSize(18))
					ui.DynamicOn(reading.Get, func(h driveReading) {
						if h.at.IsZero() {
							ui.Text(locales.Loading()).Style(stMuted)
							return
						}
						status, color, tip := locales.DriveUnknown(), colMuted, locales.DriveHelp()
						if runtime.GOOS == "linux" {
							tip = locales.DriveLinuxHelp()
						}
						if h.Passed != nil {
							status, color = locales.DriveOK(), colTeal
							if !*h.Passed {
								status, color = locales.DriveWarning(), colRose
							}
							tip = fmt.Sprintf(locales.DriveUpdated(), h.at.Format("15:04:05"))
						}
						ui.Row().Style(s.Align(s.Center), s.Gap(5), s.Margin(0, 0, 0, 6)).Tooltip(tip).Children(func() {
							diskDot(color)
							ui.Text(status).Style(stMicroLabel, s.TextColor(color))
						})
					})
				} else {
					ui.Text(locales.DriveHealth()).Style(stInlineLink).OnClick(cancelScan)
					ui.Icon(icoChevronRight).Style(stChevron, s.TextColor(colSubtle))
					ui.Text(locales.DriveUsage()).Style(stSecTitle, s.FontSize(18))
				}
				ui.Spacer()
				if busy {
					ui.Text(locales.Cancel()).Style(stActionBtn).OnClick(cancelScan)
					return
				}
				if result == nil {
					label := locales.DriveAnalyze()
					if runtime.GOOS == "linux" {
						label = fmt.Sprintf(locales.DriveAnalyzePath(), dirs[0])
					}
					ui.Row().Style(stActionBtn, s.Align(s.Center), s.Gap(6), s.Padding(7, 12), s.TextColor(systemOnAccent), s.Background(colAccent), s.Hover(s.Background(s.Palette.AccentHover))).Label(locales.DriveAnalyze()).Tooltip(dirs[0]).OnClick(apps).Children(func() {
						ui.Icon(icoFolder).Style(s.Width(16), s.Height(16))
						ui.Text(label)
					})
				} else if result.path != "" {
					ui.Row().Style(stInlineLink, s.Gap(6), s.Align(s.Center)).Label(locales.DriveRescan()).OnClick(func() { start(result.path) }).Children(func() {
						ui.Icon(icoRefresh).Style(s.Width(15), s.Height(15))
						ui.Text(locales.DriveRescan())
					})
				}
				ui.Row().Style(stInlineLink, s.Align(s.Center), s.Gap(4)).Label(locales.DriveDirectories()).Menu(func(m *ui.Menu) {
					for _, dir := range dirs {
						m.Item(dir).OnClick(func() { start(dir) })
					}
					if st.host.PickDiskFolder != nil {
						m.Separator()
						m.Item(locales.DriveChoose()).OnClick(func() { start("") })
					}
				}).Children(func() { ui.Text(locales.DriveDirectories()); ui.Icon(icoChevronDown).Style(stChevron) })
			})
			switch {
			case result == nil:
				ui.DynamicOn(reading.Get, func(h driveReading) { driveOverview(st, h, loading, refresh, apps, dirs[0]) })
			case busy:
				ui.Text(result.path).Style(stMuted, s.Width(s.Fill), s.SingleLine(true))
				ui.Text(func() string {
					p := progress.Get()
					return fmt.Sprintf("%s · %s · %s", locales.DriveScanning(), fmt.Sprintf(locales.DriveItems(), p.Entries), fmtDiskBytes(p.Bytes))
				}).Style(stNum)
			case result.err != nil:
				ui.Text(fmt.Sprintf(locales.DriveFailed(), result.err)).Style(stMuted, s.Width(s.Fill), s.TextColor(colRose))
			default:
				directoryView(result, st.host.RevealDiskItem)
			}
		})
	})
}

func driveOverview(st *appState, h driveReading, loading *ui.Signal[bool], refresh, apps func(), path string) {
	value := func(v *int64, unit string) func() string {
		return func() string {
			if v == nil {
				return "—"
			}
			return fmt.Sprintf("%d%s", *v, unit)
		}
	}
	var life *int64
	if h.Wear != nil {
		life = new(max(0, 100-*h.Wear))
	}
	usage := ui.NewMemo(func() [2]int64 {
		pt := latestSystem(st.snap.Get())
		if pt == nil || pt.DiskTotal == nil || pt.DiskUsed == nil || *pt.DiskTotal <= 0 {
			return [2]int64{}
		}
		return [2]int64{*pt.DiskUsed, *pt.DiskTotal}
	})
	used := func() float32 { v := usage.Get(); return float32(v[0]) / float32(max(1, v[1])) }
	diskRingLayout(func(area ui.Element) {
		area.Label(locales.DriveAnalyze() + " · " + path).Tooltip(locales.DriveAnalyze() + " · " + path).OnClick(apps)
		area.Draw(func(p *ui.Painter, r ui.Rect) {
			var rings diskRings
			rings[0] = []diskSegment{{to: used(), color: diskColors[0]}}
			for i, v := range []*int64{life, h.Spare} {
				if v != nil {
					rings[i+1] = []diskSegment{{to: float32(*v) / 100, color: diskColors[i+1]}}
				}
			}
			rings.draw(p, r, nil)
			val := "—"
			if usage.Peek()[1] > 0 {
				val = fmt.Sprintf("%.1f%%", 100*used())
			}
			ringLabel(p, r, locales.SpaceUsed(), val)
		})
		ui.Effect(func() { usage.Get(); area.Repaint() })
	}, func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(30)).Children(func() {
			name, subtitle, _ := strings.Cut(h.Device, " · ")
			st.section().Style(s.Width(s.Fill), s.Gap(5)).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
					ui.Text(name).Style(stSecTitle, s.FontSize(22), s.Grow(1), s.MinWidth(0), s.SingleLine(true)).Tooltip(h.Device)
					ui.Row().Style(stInlineLink, s.Gap(6), s.Align(s.Center)).Label(locales.DriveRefresh()).Tooltip(locales.DriveRefresh()).OnClick(refresh).Children(func() {
						ui.Text(func() string {
							if loading.Get() {
								return locales.Loading()
							}
							return h.at.Format("15:04")
						})
						ui.Icon(icoRefresh).Style(s.Width(15), s.Height(15))
					})
				})
				ui.Text(func() string {
					total := usage.Get()[1]
					if total <= 0 {
						return subtitle
					}
					if subtitle == "" {
						return locales.DriveCapacity() + " · " + fmtDiskBytes(total)
					}
					return subtitle + " · " + fmtDiskBytes(total)
				}).Style(stMuted, s.SingleLine(true))
			})
			st.section().Style(s.Width(s.Fill), s.Gap(14)).Children(func() {
				row := func(i int, label string, reading func() string, tip string) {
					line := ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(9))
					if tip != "" {
						line.Tooltip(tip)
					}
					line.Children(func() {
						diskDot(diskColors[i])
						ui.Text(label).Style(stBody)
						ui.Spacer()
						ui.Text(reading).Style(stSecTitle)
					})
				}
				row(0, locales.SpaceUsed(), func() string {
					if usage.Get()[1] == 0 {
						return "—"
					}
					return fmtDiskBytes(usage.Get()[0])
				}, "")
				row(1, locales.DriveLife(), value(life, "%"), locales.DriveLifeTip())
				row(2, locales.DriveSpare(), value(h.Spare, "%"), locales.DriveSpareTip())
			})
			st.shoot.target(ui.Box()).Style(s.Width(s.Fill), s.Columns(s.Repeat(2, s.Fr(1))), s.Gap(22)).Children(func() {
				metric := func(label string, v func() string) {
					ui.Column().Style(s.Gap(5)).Children(func() {
						ui.Text(label).Style(stMicroLabel)
						ui.Text(v).Style(stSecTitle, s.FontSize(19), s.LetterSpacing(-.35))
					})
				}
				metric(locales.DriveTemp(), value(h.Celsius, " °C"))
				metric(locales.DriveWritten(), func() string {
					if h.Written == nil {
						return "—"
					}
					return fmtDiskBytes(*h.Written)
				})
				metric(locales.DriveHours(), value(h.Hours, " h"))
				metric(locales.DriveErrors(), value(h.MediaErrors, ""))
			})
		})
	})
}

func diskDot(color s.Color) {
	ui.Box().Style(s.Width(8), s.Height(8), s.Radius(4), s.NoShrink(true), s.Background(color))
}

func bundleContents(n *diskinfo.Node) bool {
	return strings.HasSuffix(n.Name, ".app") && len(n.Children) == 1 && n.Children[0].Dir && n.Children[0].Name == "Contents"
}

func diskName(n *diskinfo.Node) string {
	if n.Name == "" {
		return locales.DriveSmall()
	}
	return n.Name
}

const diskPageSize = 10

func directoryView(result *diskScan, reveal func(string)) {

	type location struct {
		n      *diskinfo.Node
		path   string
		page   int
		filter string
	}
	var parents []location
	current := ui.NewSignal(location{n: result.root, path: result.path})
	ui.DynamicOn(current.Get, func(loc location) {
		n := loc.n
		query := ui.NewSignal(loc.filter)
		page := ui.NewSignal(loc.page)
		ui.Watch(query.Get, func(string, string) { page.Set(0) })
		back := func() {
			if len(parents) > 0 {
				last := len(parents) - 1
				parent := parents[last]
				parents = parents[:last]
				current.Set(parent)
			}
		}
		open := func(trail []*diskinfo.Node) {
			next := loc
			next.page, next.filter = page.Peek(), query.Peek()
			var steps []location
			for _, child := range trail {
				if !child.Dir {
					if child.Name != "" && reveal != nil {
						reveal(filepath.Join(next.path, child.Name))
						return
					}
					break
				}
				steps = append(steps, next)
				next = location{n: child, path: filepath.Join(next.path, child.Name)}
				if bundleContents(next.n) {
					next.n = &next.n.Children[0]
					next.path = filepath.Join(next.path, "Contents")
				}
			}
			if len(steps) == 0 {
				return
			}
			parents = append(parents, steps...)
			current.Set(next)
		}
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
			if len(parents) > 0 {
				ui.Box().Style(stIconBtn).Label(locales.DriveParent()).Tooltip(locales.DriveParent()).OnClick(back).Children(func() { ui.Icon(icoChevronLeft).Style(stChevron) })
			}
			ui.Icon(icoFolder).Style(s.Width(17), s.Height(17), s.TextColor(colAccent))
			ui.Text(loc.path).Style(stNum, s.FontSize(14), s.MinWidth(0), s.Grow(1), s.SingleLine(true)).Tooltip(loc.path)
			if len(n.Children) > diskPageSize {
				searchField(query, locales.DriveFilter(), locales.DriveFilter()).Style(s.Width(156))
			}
			ui.Text(fmtDiskBytes(n.Bytes)).Style(stNum, s.NoShrink(true))
			if reveal != nil {
				ui.Box().Style(stIconBtn).Tooltip(locales.DriveReveal()).Label(locales.DriveReveal()).OnClick(func() { reveal(loc.path) }).Children(func() { ui.Icon(icoJump).Style(s.Width(16), s.Height(16)) })
			}
		})
		hover := ui.NewSignal[*diskinfo.Node](nil)
		directoryList(result, n, page, query, hover, open, reveal != nil)
	})
}

func directoryList(result *diskScan, n *diskinfo.Node, page *ui.Signal[int], query *ui.Signal[string], hover *ui.Signal[*diskinfo.Node], open func([]*diskinfo.Node), canReveal bool) {
	ui.DynamicOn(query.Get, func(q string) {
		q = strings.ToLower(strings.TrimSpace(q))
		var matches []int
		count := len(n.Children)
		if q != "" {
			for i := range n.Children {
				if strings.Contains(strings.ToLower(diskName(&n.Children[i])), q) {
					matches = append(matches, i)
				}
			}
			count = len(matches)
		}
		pages := (count + diskPageSize - 1) / diskPageSize
		ui.DynamicOn(page.Get, func(index int) {
			index = min(index, max(0, pages-1))
			diskRingLayout(func(area ui.Element) {
				directoryChart(area, n, hover, open)
			}, func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
					if n.Bytes == 0 {
						ui.Text(locales.DriveEmpty()).Style(stMuted)
					}
					if count == 0 && q != "" {
						ui.Text(locales.DriveNoMatch()).Style(stMuted)
					}
					first := index * diskPageSize
					for j := first; j < min(first+diskPageSize, count); j++ {
						i := j
						if q != "" {
							i = matches[j]
						}
						directoryRow(n, i, hover, open, canReveal)
					}
				})
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6), s.Wrap(true)).Children(func() {
					ui.Text(result.at.Format("15:04:05") + " · " + fmt.Sprintf(locales.DriveItems(), result.progress.Entries)).Style(stMuted).Tooltip(locales.DriveAllocation())
					if result.progress.Skipped > 0 {
						ui.Text(fmt.Sprintf(locales.DriveSkipped(), result.progress.Skipped)).Style(stMuted, s.TextColor(colAmber)).Tooltip(locales.DriveAllocation())
					}
					ui.Spacer()
					if pages > 1 {
						move := func(delta int) {
							if target := index + delta; target >= 0 && target < pages {
								page.Set(target)
							}
						}
						ui.Box().Style(stIconBtn).Label(locales.DrivePrevious()).OnClick(func() { move(-1) }).Children(func() { ui.Icon(icoChevronLeft).Style(stChevron) })
						ui.Text(fmt.Sprintf("%d / %d", index+1, pages)).Style(stMuted)
						ui.Box().Style(stIconBtn).Label(locales.DriveNext()).OnClick(func() { move(1) }).Children(func() { ui.Icon(icoChevronRight).Style(stChevron) })
					}
				})
			})
		})
	})
}

func directoryRow(n *diskinfo.Node, i int, hover *ui.Signal[*diskinfo.Node], open func([]*diskinfo.Node), canReveal bool) {
	child := &n.Children[i]
	name := diskName(child)
	color := colBarIdle
	if float32(child.Bytes)/float32(n.Bytes) >= minRingFraction[0] {
		color = diskColors[i%len(diskColors)]
	}
	line := ui.Row().Style(s.Width(s.Fill), s.Padding(8, 7), s.Gap(8), s.Radius(8), s.Align(s.Center), s.When(func() bool { return hover.Get() == child }, s.Background(color.Alpha(.13)))).Label(name).Tooltip(name)
	line.OnHover(func(in bool) {
		if in {
			hover.Set(child)
		} else if hover.Peek() == child {
			hover.Set(nil)
		}
	})
	if child.Dir || (child.Name != "" && canReveal) {
		line.Style(s.Cursor(s.CursorPointer)).OnClick(func() { open([]*diskinfo.Node{child}) })
	}
	line.Children(func() {
		if child.Dir {
			ui.Icon(icoFolder).Style(s.Width(17), s.Height(17), s.NoShrink(true), s.TextColor(color))
		} else {
			diskDot(color)
		}
		ui.Text(name).Style(stBody, s.Grow(1), s.MinWidth(0), s.SingleLine(true))
		ui.Text(fmtDiskBytes(child.Bytes)).Style(stNum, s.FontWeight(s.Semibold), s.NoShrink(true))
		ui.Text(fmt.Sprintf("%.1f%%", 100*float64(child.Bytes)/float64(n.Bytes))).Style(stNumMuted, s.Width(50), s.TextAlign(s.End))
		if child.Dir {
			ui.Icon(icoChevronRight).Style(stChevron, s.TextColor(colMuted))
		} else {
			ui.Box().Style(s.Width(12))
		}
	})
}
