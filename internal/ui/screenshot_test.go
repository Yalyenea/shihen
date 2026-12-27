package ui

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"

	"shihen/internal/domain"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestScreenshotSettings(t *testing.T) {
	var prefs ScreenshotPrefs
	host := &ScreenshotHost{Preferences: func() ScreenshotPrefs { return prefs }, SetPreferences: func(p ScreenshotPrefs) { prefs = p }}
	tt := ui.NewTester(RootWithHost(newFakeDashboard(), HostActions{Screenshot: host, Accounts: make(settingsManager, 10)}), 960, 680)
	defer tt.Close()
	tt.SetLocale("zh-Hans")
	waitForText(t, tt, "设置")
	for _, label := range []string{"设置", "截图", "仅图标", "不署名", "另存为 PNG", "通用", "截图"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(label, err, tt.Texts())
		}
		tt.Frame()
	}
	if !prefs.Save || !prefs.Plain || !tt.HasText("框选截图") {
		t.Fatal(prefs, tt.Texts())
	}
	if err := tt.Click("截取完整内容"); err != nil {
		t.Fatal(err)
	}
	original := *prefs.Keys
	tt.Key(ui.Cmd|ui.Shift, ui.KeyJ)
	tt.Key(ui.Cmd, ui.KeyK)
	if *prefs.Keys != original {
		t.Fatal("accepted a three-key or duplicate binding")
	}
	tt.Key(ui.Cmd, ui.KeyJ)
	if prefs.Keys[0] != (ui.KeyShortcut{Mods: ui.Cmd, Key: ui.KeyJ}).Accelerator() {
		t.Fatal(*prefs.Keys)
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Fatal(u)
	}
}

func TestScreenshotSelection(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 800, 600))
	img.SetRGBA(60, 80, color.RGBA{255, 0, 0, 255})
	var src bytes.Buffer
	if err := png.Encode(&src, img); err != nil {
		t.Fatal(err)
	}
	var prefs ScreenshotPrefs
	type result struct {
		data []byte
		save bool
	}
	out := make(chan result, 3)
	host := &ScreenshotHost{
		Capture:     func() ([]byte, error) { return src.Bytes(), nil },
		Preferences: func() ScreenshotPrefs { return prefs },
		Output:      func(b []byte, save bool) (bool, error) { out <- result{b, save}; return true, nil },
	}
	tt := ui.NewTester(func() { bindScreenshot(host) }, 400, 300)
	defer tt.Close()
	tt.SetLocale("zh-Hans")
	tt.Key(ui.Cmd, ui.KeyS)
	waitForText(t, tt, "截图已复制")
	first := <-out
	frame, err := png.Decode(bytes.NewReader(first.data))
	if err != nil || first.save || frame.Bounds().Dx() != 800 || frame.Bounds().Dy() != 600 {
		t.Fatal("signature changed the canvas despite available space, or wrong destination", err)
	}
	tt.Frame()
	prefs = ScreenshotPrefs{Plain: true, Save: true}
	start := func() {
		tt.Key(ui.Cmd, ui.KeyK)
		waitForText(t, tt, "单击截取")
	}
	cancelled := func() {
		t.Helper()
		tt.Frame()
		if tt.HasText("单击截取") || len(out) > 0 {
			t.Fatal("Escape didn't cancel selection")
		}
	}
	start()
	tt.Key(ui.Cmd, ui.KeyEscape)
	cancelled()
	start()
	tt.Press(ui.Point{X: 30, Y: 40}, 0)
	tt.MoveTo(ui.Point{X: 200, Y: 150})
	tt.Key(0, ui.KeyEscape)
	tt.Release(ui.Point{X: 200, Y: 150})
	cancelled()
	start()
	tt.Drag(ui.Point{X: 200, Y: 150}, ui.Point{X: 30, Y: 40})
	waitForText(t, tt, "截图已保存")
	second := <-out
	crop, err := png.Decode(bytes.NewReader(second.data))
	if err != nil {
		t.Fatal(err)
	}
	if !second.save || crop.Bounds().Size() != image.Pt(340, 220) || crop.At(0, 0) != (color.RGBA{255, 0, 0, 255}) {
		t.Fatal("unexpected crop", crop.Bounds(), crop.At(0, 0), second.save)
	}
}

func TestScreenshotPickElementAndWindow(t *testing.T) {
	d := newFakeDashboard()
	d.initial = sampleSnapshot(0)
	var src bytes.Buffer
	out := make(chan []byte, 1)
	host := &ScreenshotHost{
		Capture:     func() ([]byte, error) { return src.Bytes(), nil },
		Preferences: func() ScreenshotPrefs { return ScreenshotPrefs{Plain: true} },
		Output:      func(b []byte, _ bool) (bool, error) { out <- b; return true, nil },
	}
	tt := ui.NewTester(RootWithHost(d, HostActions{Screenshot: host}), 960, 680)
	defer tt.Close()
	tt.SetScale(2)
	tt.SetLocale("zh-Hans")
	waitForText(t, tt, "Terminal")
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	click("系统")
	tt.Frame()
	cpu, ok := tt.Find("性能总览 · CPU")
	if !ok {
		t.Fatal(tt.Texts())
	}
	if err := png.Encode(&src, tt.Image()); err != nil {
		t.Fatal(err)
	}
	click("快捷截图…")
	click("框选截图")
	waitForText(t, tt, "单击截取")
	tt.MoveTo(cpu.Center())
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if tt.HasText("单击截取") || len(out) > 0 {
		t.Fatal("menu capture wasn't cancelled")
	}
	for _, whole := range []bool{false, true} {
		tt.Key(ui.Cmd, ui.KeyK)
		waitForText(t, tt, "单击截取")
		tt.MoveTo(cpu.Center())
		if whole {
			tt.Key(0, ui.KeySpace)
		}
		tt.ClickAt(cpu.Center())
		waitForText(t, tt, "截图已复制")
		img, err := png.Decode(bytes.NewReader(<-out))
		if err != nil {
			t.Fatal(err)
		}
		want := image.Pt(int(cpu.W)+2*shotInset, int(cpu.H)+2*shotInset).Mul(2)
		if whole {
			want = image.Pt(1920, 1360)
		}
		if img.Bounds().Size() != want || !tt.HasText("性能总览 · GPU") {
			t.Fatalf("whole=%v: crop %v, want %v; page %v", whole, img.Bounds(), want, tt.Texts())
		}
	}
}

func TestScreenshotScrollContent(t *testing.T) {
	var page shotPage
	tt := ui.NewTester(func() {
		ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			ui.Box().Style(s.Width(40), s.Height(s.Fill))
			page.scroll = ui.ScrollView().Style(s.Grow(1), s.Height(s.Fill))
			page.scroll.Children(func() {
				page.body = ui.Column().Style(s.Width(s.Fill))
				page.body.Children(func() {
					page.toolbar = ui.Box().Style(s.Width(s.Fill), s.Height(20))
					for i := range 7 {
						ui.Box().Style(s.Width(s.Fill), s.Height(43), s.Background(s.RGB(uint8(10+i), 0, 0)))
					}
				})
			})
		})
	}, 210, 132)
	defer tt.Close()
	tt.SetScale(2)
	page.scroll.ScrollTo(0, 70)
	tt.Frame()
	before := page.body.Bounds()
	host := &ScreenshotHost{Capture: func() ([]byte, error) {
		tt.Frame()
		var buf bytes.Buffer
		err := png.Encode(&buf, tt.Image())
		return buf.Bytes(), err
	}}
	img, err := page.capture(host, color.RGBA{}, 2)
	if err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if img.Bounds().Size() != image.Pt(340, 602) || page.body.Bounds() != before {
		t.Fatal(img.Bounds(), before, page.body.Bounds())
	}
	for y := range 602 {
		if got := img.At(1, y); got != (color.RGBA{R: uint8(10 + y/86), A: 255}) {
			t.Fatalf("row %d: %v", y, got)
		}
	}
}

func TestScreenshotClearOfWindowControls(t *testing.T) {
	d := newFakeDashboard()
	d.initial = sampleSnapshot(0)
	d.initial.Status[0].State = domain.Error
	host := HostActions{KeyboardEnabled: true, Screenshot: &ScreenshotHost{Preferences: func() ScreenshotPrefs { return ScreenshotPrefs{} }}}
	tt := ui.NewTester(RootWithHost(d, host), 960, 680)
	defer tt.Close()
	tt.SetLocale("en")
	waitForText(t, tt, "Collection status")
	for _, width := range []float32{960, 918, 744, 560} {
		tt.Resize(width, 680)
		tt.SetDark(width < 800)
		tt.SetTitleBar(ui.TitleBar{Height: 52, Right: 138, Bottom: 52})
		tt.Frame()
		end := float32(0)
		for _, label := range []string{"Toggle sidebar", "Back", "Forward", "Overview", "System", "Apps", "Keyboard", "AI", "Settings", "Screenshots…", "Collection status"} {
			r, ok := tt.Find(label)
			if !ok || r.X < end || r.X+r.W > width-138 || r.W < 10 || r.Y+r.H > 52 {
				t.Fatalf("width %v: %q %+v after %v, found=%v", width, label, r, end, ok)
			}
			if label == "Overview" {
				name, found := tt.Find("Shihen")
				if !found || !r.Contains(name.Center()) || name.X-r.X < 18 {
					t.Fatalf("brand %v outside overview tab %v", name, r)
				}
			}
			end = r.X + r.W
		}
	}
}
