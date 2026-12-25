package domain

const StorageHistoryDays = 30

// StorageReading tracks the main database at one instant. Day is the local
// calendar date at the time of measurement, even if the user later travels.
type StorageReading struct {
	Day          string
	MeasuredMS   int64
	HourlyBefore int64
	DailyBefore  int64
	Space        StorageSpace
}

func (s StorageSpace) Used() int64 {
	return s.Apps + s.Keys + s.System + s.AppSystem + s.AIUsage + s.Quotas + s.Accounts + s.Other
}
