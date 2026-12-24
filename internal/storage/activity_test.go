package storage

import (
	"strings"
	"testing"
	"time"

	"shihen/internal/domain"
)

func TestActivityDays(t *testing.T) {
	ctx := t.Context()
	s := openTest(t, ":memory:")
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 2, 12, 0, 0, 0, loc)
	midnight := time.Date(2026, 11, 2, 0, 0, 0, 0, loc).UnixMilli()
	read := func() []domain.ActivityDay {
		days, err := s.ReadActivity(ctx, now)
		if err != nil || len(days) != 365 {
			t.Fatal(err, len(days))
		}
		return days
	}
	write := func(b domain.Batch) {
		if err := s.Write(ctx, b); err != nil {
			t.Fatal(err)
		}
	}
	initial := read()
	var short, long bool
	for i, d := range initial {
		if i > 0 && initial[i-1].EndMS != d.StartMS {
			t.Fatal("gap", i)
		}
		short = short || d.EndMS-d.StartMS == 23*3600000
		long = long || d.EndMS-d.StartMS == 25*3600000
	}
	if !short || !long || initial[364].StartMS != midnight {
		t.Fatal("calendar", initial[364])
	}
	app := domain.Session{SessionID: "a", StartMS: midnight - 90000, EndMS: midnight - 1000, Kind: "unfiltered", AppID: new("a"), AppName: new("App")}
	u := domain.Usage{AIGroup: domain.AIGroup{Source: "ai:codex", Agent: "codex"}, AtMS: midnight - 1, EventID: strings.Repeat("ab", 32), OutputTokens: new(int64(29))}
	write(domain.Batch{
		Sessions: []domain.Session{app, {SessionID: "b", Kind: "idle", StartMS: midnight - 26*3600000, EndMS: midnight - 26*3600000 + 1000}},
		Keys: []domain.KeyMinute{
			{MinuteMS: midnight - 60000, ObservedMS: 6000, Counts: domain.KeyCounts{Alpha: 2, Shortcut: 1}},
			{MinuteMS: midnight, ObservedMS: 1000},
		},
		AI: domain.AIPage{Usage: []domain.Usage{u}},
	})
	before := read()
	if before[362].Observed != domain.ActivityMonitor || before[362].ActiveMS != 0 || before[364].Observed != domain.KeyboardMonitor || before[363].AITokens != 29 || before[363].Keystrokes != 3 || before[363].ActiveMS != 89000 {
		t.Fatal(before[362:])
	}
	if before[363].Apps["a"].ActiveMS != 89000 || before[363].Apps["a"].Name != "App" || before[363].TokensByAgent["codex"] != 29 {
		t.Fatal("missing breakdown", before[363])
	}
	app.EndMS = midnight + 10000
	u.AtMS = midnight
	write(domain.Batch{Sessions: []domain.Session{app}, AI: domain.AIPage{Usage: []domain.Usage{u}}})
	days := read()
	if days[363].ActiveMS != 90000 || days[364].ActiveMS != 10000 || days[363].AITokens != 0 || days[364].AITokens != 29 || before[363].AITokens != 29 || initial[363].Observed != 0 {
		t.Fatal(days[363:])
	}
	if days[363].Apps["a"].ActiveMS != 90000 || days[364].Apps["a"].ActiveMS != 10000 || days[363].TokensByAgent["codex"] != 0 || days[364].TokensByAgent["codex"] != 29 || before[363].Apps["a"].ActiveMS != 89000 {
		t.Fatal("stale or mutated breakdown")
	}
	for _, d := range days[362:] {
		h, err := s.Read(ctx, domain.Window{FromMS: d.StartMS, ToMS: min(now.UnixMilli(), d.EndMS), Location: loc})
		if err != nil || len(h.Days) != 1 || h.ActiveMS+h.UnfilteredMS != d.ActiveMS || h.Keys.Total != d.Keystrokes || h.Days[0].AI.InputTokens+h.Days[0].AI.OutputTokens != d.AITokens {
			t.Fatal(err, h, d)
		}
	}
	now = now.AddDate(0, 0, 1)
	if read()[363].AITokens != 29 {
		t.Fatal("midnight")
	}
	write(domain.Batch{AI: domain.AIPage{ReplacedCodexIDs: []string{u.EventID}}})
	if read()[363].AITokens != 0 {
		t.Fatal("replacement")
	}
	if err := s.Prune(ctx, midnight); err != nil {
		t.Fatal(err)
	}
	if got := read(); got[362].Observed != 0 || got[363].ActiveMS != 10000 {
		t.Fatal(got[362:])
	}
	if err := s.Clear(ctx, "apps"); err != nil {
		t.Fatal(err)
	}
	if got := read(); got[363].Observed != domain.KeyboardMonitor {
		t.Fatal(got[363])
	}
}

func TestCSVText(t *testing.T) {
	for _, s := range []string{"=2+2", " +text", "-name", "@input", "\tcmd", "\rline", "\nnext"} {
		if csvText(s) != "'"+s {
			t.Fatal(s)
		}
	}
	if csvText("应用, Editor") != "应用, Editor" {
		t.Fatal("ordinary text changed")
	}
}
