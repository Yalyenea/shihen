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
	for i := range 10 {
		root.Children = append(root.Children, diskinfo.Node{Name: fmt.Sprintf("file%d", i), Bytes: 3})
	}
	var shown string
	tt := ui.NewTester(func() {
		ui.Column().Style(s.Width(s.Fill)).Children(func() {
			directoryView(&diskScan{root: root, path: root.Name, at: time.Now()}, func(path string) { shown = path })
		})
	}, 960, 680)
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
	click("下一页")
	click("file9")
	if shown != filepath.Join("apps", "file9") {
		t.Fatal(shown)
	}
	click("筛选当前目录")
	tt.Type("eDiT")
	tt.Frame()
	if tt.HasText("file9") || !tt.HasText("Editor.app") {
		t.Fatal(tt.Texts())
	}
	click("Editor.app")
	click("上一级")
	if tt.HasText("file0") || !tt.HasText("Editor.app") {
		t.Fatal(tt.Texts())
	}
}
