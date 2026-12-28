package ui

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"shihen/internal/diskinfo"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestDirectoryChartNavigation(t *testing.T) {
	root := &diskinfo.Node{Name: "apps", Dir: true, Bytes: 100}
	bundle := diskinfo.Node{Name: "Editor.app", Dir: true, Bytes: 70, Children: []diskinfo.Node{
		{Name: "Contents", Dir: true, Bytes: 70, Children: []diskinfo.Node{{Name: "binary", Bytes: 70}}},
	}}
	root.Children = append(root.Children, bundle)
	for i := range 29 {
		root.Children = append(root.Children, diskinfo.Node{Name: fmt.Sprintf("file%d", i), Bytes: 1})
	}
	root.Children = append(root.Children, diskinfo.Node{Name: "archive", Dir: true, Bytes: 1, Children: []diskinfo.Node{{Name: "old", Bytes: 1}}})
	var shown string
	scan := ui.NewSignal(&diskScan{root: root, path: root.Name, at: time.Now()})
	tt := ui.NewTester(func() {
		ui.Column().Style(s.Width(s.Fill)).Children(func() {
			st := &appState{host: HostActions{RevealDiskItem: func(path string) { shown = path }}}
			var trail []*diskLocation
			ui.DynamicOn(scan.Get, func(result *diskScan) { st.browseDirectory(result, fmtDiskBytes, &trail) })
		})
	}, 960, 680)
	refresh := func() {
		next := *root
		scan.Set(&diskScan{root: &next, path: next.Name, at: time.Now()})
		tt.Frame()
	}
	defer tt.Close()
	tt.SetLocale("zh-Hans")
	tt.Frame()
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err, tt.Texts())
		}
	}
	box, ok := tt.Find("空间分布")
	if !ok || box.W < 450 || box.W != box.H {
		t.Fatalf("default ring area %v", box)
	}
	tt.Resize(560, 640)
	tt.SetDark(true)
	tt.Frame()
	small, _ := tt.Find("空间分布")
	item, _ := tt.Find("Editor.app")
	if small.W < 400 || small.W != small.H || item.Y < small.Y+small.H {
		t.Fatalf("stacked layout %v %v", small, item)
	}
	tt.Resize(1280, 900)
	tt.Frame()
	large, _ := tt.Find("空间分布")
	if large.W <= box.W || large.W != large.H {
		t.Fatalf("large ring area %v", large)
	}
	box = large
	// The top-left bend of the outermost logo stroke.
	tt.ClickAt(ui.Point{X: box.X + box.W*14/86, Y: box.Y + box.H*25/86})
	tt.Frame()
	click("binary")
	if shown != filepath.Join("apps", "Editor.app", "Contents", "binary") {
		t.Fatal(shown)
	}
	click("上一级")
	first, ok := tt.Find("Editor.app")
	if !ok || tt.HasText("下一页") {
		t.Fatal(tt.Texts())
	}
	tt.Scroll(first.Center(), 0, 3000)
	tt.Frame()
	click("file28")
	if shown != filepath.Join("apps", "file28") {
		t.Fatal(shown)
	}
	click("archive")
	refresh()
	if !tt.HasText("old") {
		t.Fatal("lost folder on rescan", tt.Texts())
	}
	click("上一级")
	tt.Frame()
	if !tt.HasText("archive") || tt.HasText("Editor.app") {
		t.Fatal("lost scroll position", tt.Texts())
	}
	click("筛选当前目录")
	tt.Type("eDiT")
	tt.Frame()
	if chart, _ := tt.Find("空间分布"); chart != large || tt.HasText("file28") || !tt.HasText("Editor.app") {
		t.Fatal(tt.Texts())
	}
	click("Editor.app")
	refresh()
	if !tt.HasText("binary") {
		t.Fatal("lost bundle subfolder on rescan", tt.Texts())
	}
	click("上一级")
	if tt.HasText("file0") || !tt.HasText("Editor.app") {
		t.Fatal(tt.Texts())
	}
}
