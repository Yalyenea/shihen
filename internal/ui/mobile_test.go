package ui

import (
	"context"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"shihen/internal/domain"
	"shihen/internal/remote"

	"github.com/egoist/mygo/ui"
)

func TestMobileUsageOnDemand(t *testing.T) {
	m := remote.New(t.Context(), filepath.Join(t.TempDir(), "devices.json"), nil, nil)
	var reads atomic.Int32
	var resume func()
	host := MobileHost{
		Usage: func(context.Context) (domain.AppUsageWeek, error) {
			n := reads.Add(1)
			if n == 1 {
				return domain.AppUsageWeek{}, nil
			}
			w := domain.AppUsageWeek{Granted: true}
			// A refresh after midnight shifts the same date one column left.
			for i := int(n) - 1; i < int(n)+6; i++ {
				name := "App " + strconv.Itoa(i)
				ms := int64(i) * 60000
				w.Days = append(w.Days, domain.AppUsageDay{Date: "6/" + strconv.Itoa(i), ActiveMS: ms, Apps: []domain.AppActivity{{Name: name, ActiveMS: ms}}})
			}
			return w, nil
		},
		OnResume: func(fn func()) func() { resume = fn; return func() { resume = nil } },
	}
	tt := ui.NewTester(Mobile(m, host), 320, 640)
	defer tt.Close()
	tt.SetLocale("zh-Hans")
	tt.Frame()
	if reads.Load() != 0 || resume != nil {
		t.Fatal("read private history on the overview")
	}
	click := func(name string) {
		t.Helper()
		if err := tt.Click(name); err != nil {
			t.Fatal(err, tt.Texts())
		}
		tt.Advance(200 * time.Millisecond)
	}
	click("应用")
	waitForText(t, tt, "授权查看使用情况")
	resume()
	waitForText(t, tt, "App 7")
	click("6/3 · 3m")
	if !tt.HasText("App 3") || tt.HasText("App 7") || reads.Load() != 2 {
		t.Fatal(tt.Texts())
	}
	resume()
	waitForText(t, tt, "6/8")
	if !tt.HasExactText("App 3") {
		t.Fatal("lost selected day after midnight", tt.Texts())
	}
	click("总览")
	if resume != nil || tt.HasText("App 3") {
		t.Fatal("usage view still active after leaving")
	}
}

func TestMobileStopsPeerPolling(t *testing.T) {
	// A missing SSH executable lets us observe a subscription without networking.
	t.Setenv("PATH", t.TempDir())
	m := remote.NewPhone(t.Context(), filepath.Join(t.TempDir(), "devices.json"), nil)
	m.Pause(false)
	if err := m.Save(remote.Device{Address: "desk"}, ""); err != nil {
		t.Fatal(err)
	}
	host := MobileHost{
		Usage:        func(context.Context) (domain.AppUsageWeek, error) { return domain.AppUsageWeek{}, nil },
		OnResume:     func(func()) func() { return func() {} },
		ChosenLocale: func() string { return "" },
		Theme:        func() string { return "system" },
		Scan:         func(func(string)) { ui.Text("scanner") },
	}
	tt := ui.NewTester(Mobile(m, host), 360, 740)
	defer tt.Close()
	tt.SetLocale("zh-Hans")
	tt.Frame()
	check := func(label string, watching bool) {
		t.Helper()
		if label != "" {
			if err := tt.Click(label); err != nil {
				t.Fatal(err)
			}
			tt.Advance(400 * time.Millisecond)
		}
		for deadline := time.Now().Add(time.Second); time.Now().Before(deadline); {
			tt.Frame()
			err := m.View(time.Now(), nil).Rows[1].Err
			if watching && err == remote.ErrSSH || !watching && err == nil {
				return
			}
			time.Sleep(time.Millisecond)
		}
		t.Fatalf("after %q: expected monitoring=%t", label, watching)
	}
	check("", true)
	if tt.HasText("共享手机") {
		check("共享手机", false)
		check("返回", true)
		check("实时监控 · 本机", false)
		check("返回", true)
	}
	check("应用", false)
	check("总览", true)
	check("设置", false)
	check("返回", true)
	check("添加设备", false)
	check("扫码连接", false)
	check("返回", true)
}

func TestMobilePairing(t *testing.T) {
	m := remote.New(t.Context(), filepath.Join(t.TempDir(), "devices.json"), nil, nil)
	active := false
	scan := func(receive func(string)) {
		active = true
		ui.OnCleanup(func() { active = false })
		ui.Text("Test camera").OnClick(func() { receive("https://example.org/") })
	}
	tt := ui.NewTester(Mobile(m, MobileHost{Scan: scan, Paste: func() string { return "not a link" }}), 320, 620)
	defer tt.Close()
	tt.SetLocale("zh-Hans")
	tt.SetDark(true)
	tt.Frame()
	tap := func(label string) {
		t.Helper()
		r, ok := tt.Find(label)
		if !ok {
			t.Fatalf("missing %q in %v", label, tt.Texts())
		}
		p := ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2}
		tt.FingerDown(p)
		tt.FingerUp(p)
		tt.Advance(400 * time.Millisecond)
	}
	tap("扫码连接")
	tap("Test camera")
	if !tt.HasText("共享链接无效或已失效") {
		t.Fatal(tt.Texts())
	}
	tap("返回")
	if active {
		t.Fatal("camera retained on leaving the scanner")
	}
	tap("共享链接")
	tap("粘贴链接")
	if !tt.HasText("共享链接无效或已失效") || len(m.Devices()) != 0 {
		t.Fatal(tt.Texts())
	}
	tap("扫码连接")
	tap("共享链接")
	if active || tt.HasText("共享链接无效或已失效") {
		t.Fatal(tt.Texts())
	}
}
