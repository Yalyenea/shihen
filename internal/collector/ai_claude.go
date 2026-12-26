package collector

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"shihen/internal/domain"
)

// Claude gateways may use a tier and a provider as model namespaces.
func claudeModel(name string) string {
	if len(name) > 96 || strings.Count(name, "/") > 2 {
		return "unknown"
	}
	for part := range strings.SplitSeq(name, "/") {
		if !label.MatchString(part) {
			return "unknown"
		}
	}
	return name
}

// Claude Code can keep per-model day totals after rotating the transcripts.
// These totals don't describe individual exchanges or their cache usage.
func (s *scanner) claudeDaily(emit func(domain.Event) error) (bool, error) {
	home, err := os.Lstat(s.home)
	if errors.Is(err, os.ErrNotExist) || (err == nil && !home.IsDir()) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	path := filepath.Join(s.home, "stats-cache.json")
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !info.Mode().IsRegular() {
		return false, nil
	}
	now := time.Now()
	if sameStamp(s.claudeStats, info) && now.Before(s.claudeRefresh) {
		return s.claudeHasDaily, nil
	}
	f, err := os.OpenFile(path, transcriptFlags, 0)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer f.Close()
	actual, err := f.Stat()
	if err != nil {
		return false, err
	}
	if !os.SameFile(info, actual) {
		return false, os.ErrInvalid
	}
	var stats struct {
		DailyModelTokens []struct {
			Date          string
			TokensByModel map[string]int64
		}
	}
	if err = json.NewDecoder(io.LimitReader(f, 16<<20)).Decode(&stats); err != nil {
		return false, err
	}
	type dayKey struct {
		start, end int64
		model      string
	}
	byDay := make(map[dayKey]int64)
	for _, day := range stats.DailyModelTokens {
		parsed, err := time.Parse(time.DateOnly, day.Date)
		if err != nil {
			continue
		}
		// Anchor at local noon so midnight DST transitions still map to the right day.
		noon := time.Date(parsed.Year(), parsed.Month(), parsed.Day(), 12, 0, 0, 0, time.Local)
		at := domain.DayStart(noon, 0)
		if at.Before(usageStart) {
			continue
		}
		end := domain.DayStart(noon, 1)
		if end.After(now) {
			continue
		}
		for model, total := range day.TokensByModel {
			if total <= 0 || total > 1e15 {
				continue
			}
			byDay[dayKey{at.UnixMilli(), end.UnixMilli(), claudeModel(model)}] += total
		}
	}
	var daily []domain.AIDaily
	for k, total := range byDay {
		daily = append(daily, domain.AIDaily{StartMS: k.start, EndMS: k.end, Model: k.model, Tokens: total})
	}
	if len(daily) > 0 {
		if err := emit(domain.Event{AI: &domain.AIPage{Daily: daily}}); err != nil {
			return false, err
		}
	}
	s.claudeStats = info
	s.claudeRefresh = domain.DayStart(now, 1)
	s.claudeHasDaily = len(daily) > 0
	return s.claudeHasDaily, nil
}
