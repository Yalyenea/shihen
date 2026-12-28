package domain

import "time"

// ChordLabels maps Chords index 0..5 (SQLite chord 1..6) to primary-modifier shortcuts.
var ChordLabels = [6]string{"C", "V", "X", "Z", "S", "F"}

// Foreground represents a foreground application and idle observation.
// ObservedAt preserves the monotonic clock for reliable duration slicing.
type Foreground struct {
	ObservedAt time.Time
	AppID      string
	ResourceID string
	Name       string
	IdleMS     *int64
}

// KeyCounts stores mutually exclusive keystroke category totals.
type KeyCounts struct {
	Alpha     int64
	Digit     int64
	Enter     int64
	Backspace int64
	Modifier  int64
	Shortcut  int64
	Arrow     int64
	Space     int64
	Other     int64
}

// Total returns the sum across all nine keystroke categories.
func (k KeyCounts) Total() int64 {
	return k.Alpha + k.Digit + k.Enter + k.Backspace +
		k.Modifier + k.Shortcut + k.Arrow + k.Space + k.Other
}

// Add merges another KeyCounts delta into k.
func (k *KeyCounts) Add(other KeyCounts) {
	k.Alpha += other.Alpha
	k.Digit += other.Digit
	k.Enter += other.Enter
	k.Backspace += other.Backspace
	k.Modifier += other.Modifier
	k.Shortcut += other.Shortcut
	k.Arrow += other.Arrow
	k.Space += other.Space
	k.Other += other.Other
}

// KeyCombo holds aggregated hit counts for a normalized keyboard shortcut (e.g. "⌘C", "⌘⇧P").
type KeyCombo struct {
	Combo string
	Hits  int64
}

// KeyMinute is an incremental aggregate for a UTC minute bucket (MinuteMS % 60000 == 0).
type KeyMinute struct {
	MinuteMS   int64
	ObservedMS int64
	Counts     KeyCounts
	Chords     [6]int64
	KeyCodes   map[int]int64
	Combos     map[string]int64
}

// SystemPoint holds a point-in-time system resource observation.
// Optional fields use pointers so missing readings stay distinct from zero.
type SystemPoint struct {
	Refresh       RefreshSeconds `json:"-"`
	AtMS          int64
	Samples       *SystemSummary `json:"-"`
	PeakCPU       *float64       `json:",omitempty"`
	PeakMemory    *int64         `json:",omitempty"`
	CPUPct        *float64
	CPUUserPct    *float64
	CPUSysPct     *float64
	CPUCores      int
	GPUPct        *float64
	GPUMemUsed    *int64
	Load1         *float64
	MemUsed       *int64
	MemTotal      *int64
	MemApp        *int64
	MemWired      *int64
	MemCompressed *int64
	MemCached     *int64
	MemPressure   *string  // normal, warning or critical
	MemStallPct   *float64 // Linux PSI: time with at least one task stalled on memory over 10s
	SwapUsed      *int64
	SwapTotal     *int64
	DiskUsed      *int64
	DiskTotal     *int64
	ReadBPS       *float64
	WriteBPS      *float64
	RxBPS         *float64
	TxBPS         *float64
	BatteryPct    *float64
	BatteryMin    *int
	Charging      *bool
	OnAC          *bool
	LowPower      *bool
	Thermal       *string
}

// DBStats summarizes on-disk size, row counts, and time bounds of the SQLite store.
type DBStats struct {
	Path         string
	SizeBytes    int64
	JournalBytes int64
	Space        StorageSpace
	Growth       []StorageReading
	AppRows      int64
	KeyRows      int64
	SystemRows   int64
	AppSysRows   int64
	AIRows       int64
	OldestMS     int64
	NewestMS     int64
}

// StorageSpace counts allocated bytes, including indexes, separately from reusable pages.
type StorageSpace struct {
	Apps, Keys, System, AppSystem, AIUsage, Quotas, Accounts, Other, Free int64
}

// AppResource holds live or historically aggregated resource usage for one application.
type AppResource struct {
	Omitted   ResourceMask `json:",omitempty"` // unsupported or unobserved metrics
	AppID     string
	Name      string
	Procs     int
	Processes *ProcessResource `json:"-"`

	CPUPct         float64 // live % (100% = 1 core, matching Activity Monitor) or historical avg %
	CPUMS          int64   // sample delta or historical cumulative CPU time in ms
	GPUPct         float64 // live % or historical avg % while observed
	GPUMS          int64   // sample delta or historical cumulative GPU time in ms
	MemBytes       int64   // live physical footprint (or RSS for root procs) or historical avg
	IncludesRSS    bool    // live sample includes restricted processes measured by RSS
	MemPeakBytes   int64   // historical peak memory
	DiskReadBPS    float64 // live read rate B/s
	DiskWriteBPS   float64 // live write rate B/s
	DiskReadBytes  int64   // sample delta bytes or historical window total bytes
	DiskWriteBytes int64   // sample delta bytes or historical window total bytes
	DiskReadTotal  int64   // live cumulative process read bytes since process start
	DiskWriteTotal int64   // live cumulative process write bytes since process start
	NetRxBPS       float64 // live rx rate B/s
	NetTxBPS       float64 // live tx rate B/s
	NetRxBytes     int64   // sample delta bytes or historical window total bytes
	NetTxBytes     int64   // sample delta bytes or historical window total bytes
	NetRxTotal     int64   // live cumulative process rx bytes
	NetTxTotal     int64   // live cumulative process tx bytes
	ObservedMS     int64   // sample duration or historical observed duration in ms
}

// ProcessResource holds a single live process. Members are allocated together
// for each frame and frozen before publication, so snapshots can share them.
type ProcessResource struct {
	Started                       uint64 // platform start counter, used to distinguish reused PIDs
	PID, ParentPID                int32
	Name                          string
	Omitted                       ResourceMask
	CPUPct, GPUPct                float64
	MemBytes                      int64
	IncludesRSS                   bool
	DiskReadBPS, DiskWriteBPS     float64
	DiskReadTotal, DiskWriteTotal int64
	NetRxBPS, NetTxBPS            float64
	NetRxTotal, NetTxTotal        int64
	Next                          *ProcessResource
}

// AppResourceFrame carries one live per-app sample emitted alongside SystemPoint.
type AppResourceFrame struct {
	AtMS       int64
	IntervalMS int64
	Apps       []AppResource
}

// AppResourceMinute is an incremental per-app aggregate keyed by its starting minute.
type AppResourceMinute struct {
	Omitted        ResourceMask
	MinuteMS       int64
	FirstMinute    int64 // Offset within the sampling period.
	LastMinute     int64
	AppID          string
	Name           string
	Samples        int64
	ObservedMS     int64
	CPUMS          int64
	GPUMS          int64
	MemBytesSum    int64
	MemBytesMax    int64
	DiskReadBytes  int64
	DiskWriteBytes int64
	NetRxBytes     int64
	NetTxBytes     int64
}

// AIGroup identifies a logical attribution bucket for AI usage.
type AIGroup struct {
	Source   string
	Provider string
	Account  string
	Agent    string
	Model    string
}

// Usage is an idempotent AI usage record keyed by (Source, EventID).
type Usage struct {
	AIGroup
	EventID          string
	AtMS             int64
	SessionHash      *string
	InputTokens      *int64
	OutputTokens     *int64
	CachedTokens     *int64
	CacheWriteTokens *int64
	ReasoningTokens  *int64 // Included in OutputTokens when reported.
	Requests         *int64
}

// Quota holds the latest known balance or rate-limit window for a provider scope.
type Quota struct {
	Source                   string
	Provider                 string
	Account                  string
	Scope                    string
	AtMS                     int64
	BalanceMicros            *int64
	Currency                 *string
	Remaining                *float64
	Capacity                 *float64
	UsedPct                  *float64
	Unit                     *string
	ResetMS                  *int64
	CreditLimit, CreditsLeft *float64
	StartRemaining           *float64
	StartMS                  int64
}

// AIPage groups usage, quota samples, and cursor updates for atomic persistence.
type AIPage struct {
	Daily            []AIDaily
	Usage            []Usage
	ReplacedCodexIDs []string // Superseded counter rows during the one-time replay.
	Quotas           []Quota
	Cursors          []Cursor
}

func (p AIPage) HasUsage() bool {
	return len(p.Daily)+len(p.Usage)+len(p.ReplacedCodexIDs) > 0
}

// Session represents a continuous app_usage interval in SQLite.
type Session struct {
	SessionID  string
	Kind       string // "active", "idle", "unfiltered"
	StartMS    int64
	EndMS      int64
	AppID      *string
	ResourceID *string
	AppName    *string
	Switched   bool
}

// Batch is committed atomically in a single SQLite transaction.
type Batch struct {
	AgentReadings []AgentReading
	AgentAlerts   []AgentAlert
	Anomalies     []LoadEvent
	Sessions      []Session
	Keys          []KeyMinute
	System        []SystemPoint
	AppResources  []AppResourceMinute
	AI            AIPage
}

// AIDaily is an unsplit token total from a local daily report. No event
// time, prompt/completion split, cache counts or sessions are inferred.
type AIDaily struct {
	StartMS, EndMS int64
	Model          string
	Tokens         int64
}
