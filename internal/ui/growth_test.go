package ui

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"shihen/internal/domain"
)

func TestAnnualGrowth(t *testing.T) {
	day := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	history := make([]domain.StorageReading, 15)
	for i := range history {
		used := 100 + min(7, i)*10 + max(0, i-7)*30
		history[i] = domain.StorageReading{Day: day.AddDate(0, 0, i).Format(time.DateOnly), Space: domain.StorageSpace{Apps: int64(used), Free: 1000 - int64(used)}}
	}
	if lo, hi, ok := annualGrowth(history); !ok || lo != 3650 || hi != 10950 {
		t.Fatal(lo, hi, ok)
	}
	history[14].Space.Apps = 20
	if lo, hi, ok := annualGrowth(history); !ok || lo != 0 || hi != 3650 {
		t.Fatal(lo, hi, ok)
	}
	history[7].Space.Apps = 50
	if lo, hi, ok := annualGrowth(history); !ok || lo != 0 || hi != 0 {
		t.Fatal(lo, hi, ok)
	}
	history[4].Day = history[3].Day
	if _, _, ok := annualGrowth(history); ok {
		t.Fatal("projected despite a gap")
	}
}

func TestStorageGrowthPanel(t *testing.T) {
	d := newFakeDashboard()
	for i := range 3 {
		day := domain.DayStart(time.Now(), min(0, i-1))
		d.stats.Growth = append(d.stats.Growth, domain.StorageReading{Day: day.Format(time.DateOnly), MeasuredMS: day.UnixMilli(), Space: domain.StorageSpace{Apps: int64((3 - i) * 1024)}})
	}
	tt := ui.NewTester(Root(d), 980, 1440)
	defer tt.Close()
	tt.SetLocale("zh-Hans")
	waitForText(t, tt, "设置")
	if err := tt.Click("设置"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("存储"); err != nil {
		t.Fatal(err)
	}
	waitForText(t, tt, "今日净变化")
	if err := tt.Click("存储趋势"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("两周") || !tt.HasText("−2 KB") || tt.HasText("未来一年预计新增") {
		t.Fatal(tt.Texts())
	}
}
