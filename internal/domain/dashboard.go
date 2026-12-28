package domain

import (
	"context"
	"time"
)

// Positive ranges count local calendar days. Last24Hours is a rolling window.
type Range int

const (
	AllTime     Range = -3
	Last24Hours Range = -2
	Custom      Range = -1
	Today       Range = 1
	Days3       Range = 3
	Days7       Range = 7
	Days14      Range = 14
	Days30      Range = 30
	Days90      Range = 90
)

// Window is the resolved half-open [FromMS, ToMS) interval for a Range in Location.
type Window struct {
	Range    Range
	FromMS   int64
	ToMS     int64
	Location *time.Location
}

// Daily is the common chart resolution once a range exceeds 36 hours.
func (w Window) Daily() bool { return w.ToMS-w.FromMS > (36 * time.Hour).Milliseconds() }

// ResolveWindow applies the same local calendar and rolling bounds to views and exports.
func ResolveWindow(now time.Time, r Range, customFromMS, customToMS int64) Window {
	// A just-committed sample can have exactly the reader's millisecond.
	// The upper bound is exclusive, including for live quota refreshes.
	end := now.UnixMilli() + 1
	if r == Custom && customToMS > customFromMS {
		to := min(customToMS, end)
		if to <= customFromMS {
			to = customToMS
		}
		return Window{Range: Custom, FromMS: customFromMS, ToMS: to, Location: now.Location()}
	}
	if r == AllTime {
		return Window{Range: r, ToMS: end, Location: now.Location()}
	}
	if r == Last24Hours {
		return Window{Range: r, FromMS: end - (24 * time.Hour).Milliseconds(), ToMS: end, Location: now.Location()}
	}
	if r <= 0 {
		r = Today
	}
	return Window{Range: r, FromMS: RetentionCutoff(now, int(r)), ToMS: end, Location: now.Location()}
}

func RetentionCutoff(now time.Time, retentionDays int) int64 {
	if retentionDays <= 0 {
		return 0
	}
	return DayStart(now, 1-retentionDays).UnixMilli()
}

// DayStart returns the first instant of the local calendar date offset from t.
// Compute the date before applying the zone: a missing midnight may resolve
// to 23:00 the day before, and a repeated midnight can resolve to its second occurrence.
func DayStart(t time.Time, offset int) time.Time {
	y, m, d := t.Date()
	y, m, d = time.Date(y, m, d+offset, 0, 0, 0, 0, time.UTC).Date()
	start := time.Date(y, m, d, 0, 0, 0, 0, t.Location())
	if start.Day() != d {
		_, next := start.ZoneBounds()
		return next
	}
	prev := start.Add(-time.Nanosecond)
	if prev.Day() == d {
		_, before := prev.Zone()
		_, after := start.Zone()
		return start.Add(time.Duration(after-before) * time.Second)
	}
	return start
}

// Activity summarizes foreground active, idle, unfiltered, switch, and focus metrics.
type Activity struct {
	ActiveMS     int64
	IdleMS       int64
	UnfilteredMS int64
	Sessions     int64
	Switches     int64
	FocusMS      int64
	FocusCount   int64
}

// AppTotal aggregates Activity for a single application.
type AppTotal struct {
	AppID             string
	Name              string
	ResourceID        string `json:"-"`
	ResourceAmbiguous bool   `json:"-"`
	Activity
}

// Keyboard aggregates keystroke totals, coverage, cadence, top shortcuts, and heatmap frequencies.
type Keyboard struct {
	ObservedMS    int64
	Counts        KeyCounts
	Total         int64
	ActiveMinutes int64
	KPM           *float64
	Chords        [6]int64
	KeyCodes      map[int]int64
	Combos        []KeyCombo
}

// AIUsageInterval is the fixed resolution of stored AI usage.
const AIUsageInterval = 30 * time.Minute

// AIBucket aggregates AI token and request totals for one time slot.
type AIBucket struct {
	DailyTokens   int64 `json:",omitempty"`
	InputTokens   int64
	CachedTokens  int64
	OutputTokens  int64
	Requests      int64
	Events        int64
	CountedEvents int64
}

// Bucket aggregates Activity, Keyboard, AI, and sampled SystemPoint for an hour or day slot.
type Bucket struct {
	StartMS int64
	EndMS   int64
	Activity
	Keys        Keyboard
	AI          AIBucket
	AIByAgent   map[string]AIBucket
	QuotaPoints []Quota `json:",omitempty"`
	System      *SystemPoint
}

// AITotal aggregates AI usage metrics per AIGroup across the selected Window.
type AITotal struct {
	DailyTokens int64 `json:",omitempty"`
	AIGroup
	InputTokens      *int64
	OutputTokens     *int64
	CachedTokens     *int64
	CacheWriteTokens *int64
	ReasoningTokens  *int64 // Included in OutputTokens when reported.
	Requests         *int64
	Sessions         *int64
	PartialRequests  bool
}

// TrayQuery limits reads to the visible tray and Quick View items.
type TrayQuery struct {
	Activity, Quotas bool
	TokenRange       Range
}

// TokenUsage is a Quick View total independent of the dashboard's date range.
type TokenUsage struct {
	Range   Range
	Total   int64
	ByAgent map[string]int64
}

// History is read-only and shared by all snapshots of one query revision.
type History struct {
	AgentAlerts []AgentAlert `json:",omitempty"`
	Anomalies   []LoadEvent  `json:",omitempty"`
	Window      Window
	Activity
	Apps          []AppTotal
	SysApps       []AppResource
	PartialSystem bool `json:",omitempty"`
	PartialAI     bool `json:",omitempty"`
	System        *SystemPoint
	Keys          Keyboard
	HourlyKeyPeak int64 `json:"-"`
	Hours         []Bucket
	AIIntervals   []Bucket `json:"-"`
	Days          []Bucket
	AI            []AITotal
	AISessions    map[string]int64 // Distinct sessions by agent across models.
	Quotas        []Quota
	LiveQuotas    []Quota `json:"-"`
}

// RecentSpan is the shared time axis for the live system readings.
const RecentSpan = 2 * time.Minute

// AppActivity is an application's foreground time within one local day.
type AppActivity struct {
	Name     string
	ActiveMS int64
}

// AppUsageWeek is a local, on-demand report from the phone's usage service.
type AppUsageWeek struct {
	Granted bool
	Days    []AppUsageDay
}

type AppUsageDay struct {
	Date     string
	ActiveMS int64
	Apps     []AppActivity
	Partial  bool
	Missing  bool
}

// ActivityDay is one local calendar day. Observed distinguishes measured zero from missing data.
type ActivityDay struct {
	StartMS, EndMS                 int64
	ActiveMS, Keystrokes, AITokens int64
	Observed                       ResourceMask
	Apps                           map[string]AppActivity // keyed by stable app ID
	TokensByAgent                  map[string]int64
}

// Snapshot is an immutable frame pushed from the service engine to the UI.
type Snapshot struct {
	QuickUsage      *TokenUsage    `json:"-"`
	Agents          AgentResources `json:"-"`
	QuotaSources    []QuotaSource  `json:"-"`
	Temperatures    Temperatures   `json:"-"` // live tray rendering only
	HistoryRevision uint64         // advances only on a new history query, independently of live samples
	AsOfMS          int64
	LastCommitMS    int64
	Selected        Range
	CustomFromMS    int64
	CustomToMS      int64
	History         *History
	ActivityDays    []ActivityDay
	Accounts        []AccountView
	Current         *Foreground
	Recent          []SystemPoint
	LiveApps        []AppResource
	LiveAppsMS      int64 `json:"-"`
	LiveIntervalMS  int64 `json:"-"`
	Status          []Status
	KeyboardEnabled bool
	IdleMinutes     int
	RetentionDays   int
	RollingUp       bool
}

// QuotaTrendReader resolves one visible series independently of daily usage buckets.
type QuotaTrendReader interface {
	ReadQuotaTrend(context.Context, Window, Quota) ([]Bucket, error)
}

// Dashboard is the sole interface between the service engine and the native UI.
type Dashboard interface {
	AppTrendReader
	QuotaTrendReader
	Updates() <-chan *Snapshot
	Select(Range)
	SelectCustom(fromMS, toMS int64)
	SetKeyboard(bool)
	SetIdleMinutes(int)
	SetRetentionDays(int)
	CountBefore(context.Context, int64) (int64, error)
	Stats(context.Context) (DBStats, error)
	Clear(context.Context, string) error
	Export(context.Context, Window, string, string) error
}
