package collector

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"shihen/internal/domain"
)

func newAmp() usageSource {
	return newUsageDocuments("amp", func(home string) []usageDocument {
		data := os.Getenv("XDG_DATA_HOME")
		if !filepath.IsAbs(data) {
			data = filepath.Join(home, ".local", "share")
		}
		return []usageDocument{{filepath.Join(data, "amp", "threads"), "T-*.json", ampThread}}
	})
}

type ampCounts struct {
	Input, Output, CacheReadInputTokens, CacheCreationInputTokens int64
}

// A local Amp thread can carry both a ledger and a copy of those charges
// on messages. Prefer the ledger; do not infer dates from the file mtime
// or convert Amp credits to USD.
func ampThread(dec *json.Decoder, c *checkpoint, from time.Time) ([]domain.Usage, error) {
	var doc struct {
		ID          string
		UsageLedger struct {
			Events []struct {
				Model, Timestamp string
				ToMessageID      int64
				Tokens           ampCounts
			}
		}
		Messages []struct {
			MessageID int64
			Role      string
			Usage     struct {
				Timestamp, Model                                                          string
				InputTokens, OutputTokens, CacheReadInputTokens, CacheCreationInputTokens int64
			}
		}
	}
	if err := dec.Decode(&doc); err != nil {
		return nil, err
	}
	if doc.ID == "" {
		return nil, nil
	}
	c.Session = c.hash("session", doc.ID)
	var rows []domain.Usage
	add := func(id, model, ts string, v ampCounts) {
		at, err := time.Parse(time.RFC3339Nano, ts)
		if err != nil || at.Before(from) || model == "" {
			return
		}
		for _, n := range []int64{v.Input, v.Output, v.CacheReadInputTokens, v.CacheCreationInputTokens} {
			if n < 0 || n > 1e12 {
				return
			}
		}
		t := tokens{Input: v.Input + v.CacheReadInputTokens + v.CacheCreationInputTokens, Cached: v.CacheReadInputTokens, Output: v.Output}
		if !t.valid() || t == (tokens{}) {
			return
		}
		u := c.usage("amp", "amp", model, c.hash(c.Session, id), at, t)
		if v.CacheCreationInputTokens > 0 {
			u.CacheWriteTokens = new(v.CacheCreationInputTokens)
		}
		rows = append(rows, u)
	}
	// A message may appear before its ledger entry. Reuse its event ID
	// when the ledger later identifies it, so a refresh replaces the row.
	billed := map[int64]bool{}
	for i, e := range doc.UsageLedger.Events {
		id := "ledger:" + strconv.Itoa(i)
		if e.ToMessageID > 0 && !billed[e.ToMessageID] {
			id = "message:" + strconv.FormatInt(e.ToMessageID, 10)
		}
		n := len(rows)
		add(id, e.Model, e.Timestamp, e.Tokens)
		if len(rows) > n {
			billed[e.ToMessageID] = true
		}
	}
	if !billed[0] {
		for _, m := range doc.Messages {
			if m.Role != "assistant" || m.MessageID <= 0 || billed[m.MessageID] {
				continue
			}
			v := m.Usage
			add("message:"+strconv.FormatInt(m.MessageID, 10), v.Model, v.Timestamp, ampCounts{v.InputTokens, v.OutputTokens, v.CacheReadInputTokens, v.CacheCreationInputTokens})
		}
	}
	return rows, nil
}
