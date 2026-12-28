package ui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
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
				st.directoryView(result, fmtDiskBytes)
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
	diskRingLayout(func(area ui.Element) {
		area.Label(locales.DriveAnalyze() + " · " + path).Tooltip(locales.DriveAnalyze() + " · " + path).OnClick(apps)
		area.Draw(func(p *ui.Painter, r ui.Rect) {
			var rings diskRings
			v := usage.Peek()
			used := float32(v[0]) / float32(max(1, v[1]))
			rings[0] = []diskSegment{{to: used, color: diskColors[0]}}
			for i, v := range []*int64{life, h.Spare} {
				if v != nil {
					rings[i+1] = []diskSegment{{to: float32(*v) / 100, color: diskColors[i+1]}}
				}
			}
			rings.draw(p, r, nil)
			val := "—"
			if v[1] > 0 {
				val = fmt.Sprintf("%.1f%%", 100*used)
			}
			ringLabel(p, r, locales.SpaceUsed(), val)
		})
		ui.Effect(func() { usage.Get(); area.Repaint() })
	}, func(_ ui.Element) {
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
	if bundleContents(n) {
		return strings.TrimSuffix(n.Name, ".app")
	}
	return n.Name
}

type diskLocation struct {
	n      *diskinfo.Node
	path   string
	scroll *ui.ScrollState
	query  *ui.Signal[string]
}

func newDiskLocation(n *diskinfo.Node, path string) *diskLocation {
	return &diskLocation{n: n, path: path, scroll: ui.NewScrollState(), query: ui.NewSignal("")}
}

func (st *appState) directoryView(result *diskScan, size func(int64) string) {
	st.browseDirectory(result, size, nil)
}

func (st *appState) browseDirectory(result *diskScan, size func(int64) string, trail *[]*diskLocation) {
	reveal := st.host.RevealDiskItem
	var parents []*diskLocation
	start := newDiskLocation(result.root, result.path)
	if trail != nil {
		// Resolve the saved path against fresh nodes. If a folder disappeared,
		// keep the deepest surviving ancestor and its own scroll/filter state.
		for _, prev := range *trail {
			if prev.path != start.path {
				rel, err := filepath.Rel(start.path, prev.path)
				if err != nil || !filepath.IsLocal(rel) {
					break
				}
				node := start.n
				for _, part := range strings.Split(rel, string(filepath.Separator)) {
					i := slices.IndexFunc(node.Children, func(n diskinfo.Node) bool { return n.Dir && n.Name == part })
					if i < 0 {
						node = nil
						break
					}
					node = &node.Children[i]
				}
				if node == nil {
					break
				}
				parents = append(parents, start)
				start = newDiskLocation(node, prev.path)
			}
			start.query, start.scroll = prev.query, prev.scroll
		}
	}
	current := ui.NewSignal(start)
	if trail != nil {
		ui.Watch(current.Get, func(loc, _ *diskLocation) { *trail = append(slices.Clone(parents), loc) })
	}
	hover := ui.NewSignal[*diskinfo.Node](nil)
	back := func() {
		if len(parents) == 0 {
			return
		}
		last := len(parents) - 1
		parent := parents[last]
		parents = parents[:last]
		hover.Set(nil)
		current.Set(parent)
	}
	open := func(trail []*diskinfo.Node) {
		next := current.Peek()
		var steps []*diskLocation
		for _, child := range trail {
			if !child.Dir {
				if child.Name != "" && reveal != nil {
					reveal(filepath.Join(next.path, child.Name))
				}
				return
			}
			steps = append(steps, next)
			path := filepath.Join(next.path, child.Name)
			if bundleContents(child) {
				child = &child.Children[0]
				path = filepath.Join(path, child.Name)
			}
			next = newDiskLocation(child, path)
		}
		parents = append(parents, steps...)
		hover.Set(nil)
		current.Set(next)
	}
	ui.DynamicOn(current.Get, func(loc *diskLocation) {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
			if loc.n != result.root {
				ui.Box().Style(stIconBtn).Role(ui.RoleButton).Focusable().Label(locales.DriveParent()).Tooltip(locales.DriveParent()).OnClick(back).Children(func() { ui.Icon(icoChevronLeft).Style(stChevron) })
			}
			ui.Icon(icoFolder).Style(s.Width(17), s.Height(17), s.TextColor(colAccent))
			ui.Text(loc.path).Style(stNum, s.FontSize(14), s.MinWidth(0), s.SingleLine(true)).TruncateMiddle().Tooltip(loc.path)
			if reveal != nil {
				ui.Box().Style(stIconBtn).Role(ui.RoleButton).Focusable().Tooltip(locales.DriveReveal()).Label(locales.DriveReveal()).OnClick(func() { reveal(loc.path) }).Children(func() { ui.Icon(icoJump).Style(s.Width(16), s.Height(16)) })
			}
			ui.Spacer()
			if result.progress.Skipped > 0 {
				ui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.Background(colRose)).Tooltip(fmt.Sprintf(locales.DriveSkipped(), result.progress.Skipped) + "\n" + locales.DriveAllocation())
			}
			scanned := fmt.Sprintf(locales.DriveItems(), result.progress.Entries)
			ui.Text(result.at.Format("15:04")).Style(stNumMuted).Tooltip(result.at.Format("15:04:05") + " · " + scanned + "\n" + locales.DriveAllocation())
		})
	})
	// Only visible application bundles need native icons. Reuse them until the scan changes.
	icons := make(map[*diskinfo.Node]*ui.Bitmap)
	icon := func(child *diskinfo.Node) *ui.Bitmap {
		if !bundleContents(child) || st.host.FileIcon == nil {
			return nil
		}
		if b, ok := icons[child]; ok {
			return b
		}
		var b *ui.Bitmap
		if data, err := st.host.FileIcon(filepath.Join(current.Peek().path, child.Name), 48); err == nil {
			b, _ = ui.DecodeBitmap(data)
		}
		icons[child] = b
		return b
	}
	// Keep the split mounted when navigating so a restored list has its final height.
	diskRingLayout(func(area ui.Element) {
		area.Children(func() {
			ui.DynamicOn(current.Get, func(loc *diskLocation) {
				plot := ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Cursor(s.CursorPointer))
				directoryChart(plot, loc.n, hover, open, size)
			})
		})
	}, func(area ui.Element) {
		ui.DynamicOn(current.Get, func(loc *diskLocation) {
			st.directoryList(loc, area, hover, open, icon, size)
		})
	})
}

func (st *appState) directoryList(loc *diskLocation, area ui.Element, hover *ui.Signal[*diskinfo.Node], open func([]*diskinfo.Node), icon func(*diskinfo.Node) *ui.Bitmap, size func(int64) string) {
	n := loc.n
	bounds := area.Size()
	st.section().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
		if len(n.Children) == 0 {
			ui.Text(locales.DriveEmpty()).Style(stMuted)
			return
		}
		matches := ui.NewMemoFunc(func() []int {
			q := strings.ToLower(strings.TrimSpace(loc.query.Get()))
			indices := make([]int, 0, len(n.Children))
			for i := range n.Children {
				name := n.Children[i].Name
				if name == "" {
					name = locales.DriveSmall()
				}
				if q == "" || strings.Contains(strings.ToLower(name), q) {
					indices = append(indices, i)
				}
			}
			return indices
		}, nil)
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Text(func() string {
				rows := matches.Get()
				if len(rows) == len(n.Children) {
					return size(n.Bytes)
				}
				var total int64
				for _, i := range rows {
					total += n.Children[i].Bytes
				}
				return size(total)
			}).Style(stSecTitle, s.FontSize(18))
			ui.Text(func() string {
				count := len(matches.Get())
				if count == 1 {
					return locales.DriveOneItem()
				}
				return fmt.Sprintf(locales.DriveItems(), count)
			}).Style(stNumMuted)
			ui.Spacer()
			if len(n.Children) > 1 {
				searchField(loc.query, locales.DriveFilter(), locales.DriveFilter()).Style(s.Width(150)).OnChange(func() {
					hover.Set(nil)
					loc.scroll.ScrollTo(0, 0)
				})
			}
		})
		// Keep the viewport stable while filtering, with whole rows beside the rings.
		height := func() float32 {
			rows := max(5, int((bounds.Get().Height-36)/diskRowHeight))
			return float32(min(len(n.Children), rows) * diskRowHeight)
		}
		ui.Show(func() bool { return len(matches.Get()) > 0 }, func() {
			list := ui.List(matches, func(i int) int { return i }, func(i int, _ ui.ListRow) {
				child := &n.Children[i]
				directoryRow(n, i, icon(child), hover, open, st.host.RevealDiskItem != nil, size)
			}).RowHeight(diskRowHeight).Style(s.Width(s.Fill), s.Height(height))
			list.TrackScroll(loc.scroll)
		}, func() {
			ui.Box().Style(s.Width(s.Fill), s.Height(height), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				ui.Text(locales.DriveNoMatch()).Style(stMuted)
			})
		})
	})
}

const diskRowHeight = 42

func directoryRow(n *diskinfo.Node, i int, icon *ui.Bitmap, hover *ui.Signal[*diskinfo.Node], open func([]*diskinfo.Node), canReveal bool, size func(int64) string) {
	child := &n.Children[i]
	share := float64(child.Bytes) / float64(n.Bytes)
	color := colBarIdle
	if float32(share) >= minRingFraction[0] {
		color = diskColors[i%len(diskColors)]
	}
	name := diskName(child)
	label := child.Name
	if label == "" {
		label = name
	}
	active := func() bool { return hover.Get() == child }
	line := ui.Row().Style(s.Width(s.Fill), s.Height(diskRowHeight), s.Padding(0, 10, 0, 0), s.Gap(8), s.Align(s.Center)).Label(label).Tooltip(label)
	line.OnHover(func(in bool) {
		if in {
			hover.Set(child)
		} else if hover.Peek() == child {
			hover.Set(nil)
		}
	})
	if child.Dir || (child.Name != "" && canReveal) {
		line.Style(s.Cursor(s.CursorPointer)).Role(ui.RoleButton).Focusable().OnClick(func() { open([]*diskinfo.Node{child}) })
	}
	line.Children(func() {
		ui.Box().Style(s.Width(24), s.Height(24), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			switch {
			case icon != nil:
				ui.Image(icon).Style(s.Width(24), s.Height(24))
			case child.Dir:
				ui.Icon(icoFolder).Style(s.Width(17), s.Height(17), s.TextColor(colMuted), s.When(active, s.TextColor(colAccent)))
			default:
				diskDot(color)
			}
		})
		ui.Text(name).Style(stBody, s.FontWeight(s.Medium), s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.When(active, s.TextColor(colAccent)))
		// Bars compare entries with the largest one. Percentages use the entire directory.
		ui.Box().Style(s.Width(s.Percent(16)), s.MaxWidth(100), s.NoShrink(true)).Children(func() {
			ui.Box().Style(s.Width(s.Percent(100*float32(child.Bytes)/float32(n.Children[0].Bytes))), s.MinWidth(2), s.Height(4), s.Radius(2), s.Background(color), s.When(active, s.Height(6), s.Radius(3)))
		})
		ui.Text(size(child.Bytes)).Style(stNum, s.Width(80), s.TextAlign(s.End), s.NoShrink(true), s.When(active, s.TextColor(colAccent)))
		pct := fmt.Sprintf("%.1f%%", 100*share)
		if share < .0005 {
			pct = "<0.1%"
		}
		ui.Text(pct).Style(stNumMuted, s.Width(48), s.NoShrink(true), s.TextAlign(s.End), s.When(active, s.TextColor(colInk)))
		if child.Dir {
			ui.Icon(icoChevronRight).Style(stChevron, s.TextColor(colSubtle), s.When(active, s.TextColor(colAccent)))
		} else {
			ui.Box().Style(s.Width(12))
		}
	})
}
