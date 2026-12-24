package collector

import (
	"encoding/json"
	"strconv"
	"time"

	"shihen/internal/domain"
)

func (c *checkpoint) qwen(line []byte, from time.Time, pos int64) *domain.Usage {
	var row struct {
		Type, UUID, SessionID, Model, Provider string
		Timestamp                              time.Time
		UsageMetadata                          *struct {
			PromptTokenCount, CandidatesTokenCount, CachedContentTokenCount *int64
			ThoughtsTokenCount, TotalTokenCount                             int64
		}
	}
	if json.Unmarshal(line, &row) != nil || row.Type != "assistant" || row.UsageMetadata == nil || row.Timestamp.IsZero() || row.Timestamp.Before(from) {
		return nil
	}
	v := row.UsageMetadata
	for _, n := range [...]*int64{v.PromptTokenCount, v.CandidatesTokenCount, &v.ThoughtsTokenCount, v.CachedContentTokenCount, &v.TotalTokenCount} {
		if n != nil && (*n < 0 || *n > 1e12) {
			return nil
		}
	}
	var t tokens
	if v.PromptTokenCount != nil {
		t.Input = *v.PromptTokenCount
	}
	if v.CandidatesTokenCount != nil {
		t.Output = *v.CandidatesTokenCount
	}
	if v.CachedContentTokenCount != nil {
		t.Cached = *v.CachedContentTokenCount
	}
	// Qwen normalizes several backends to the same schema. Only add
	// reasoning outside the output when the provider's total confirms it.
	if v.TotalTokenCount == t.Input+t.Output+v.ThoughtsTokenCount {
		t.Output += v.ThoughtsTokenCount
	}
	if !t.valid() || t == (tokens{}) {
		return nil
	}
	if row.SessionID != "" {
		c.Session = c.hash("session", row.SessionID)
	}
	// /branch copies assistant entries verbatim and preserves their UUIDs.
	id := c.hash("message", row.UUID)
	if row.UUID == "" {
		id = c.hash(c.Session, strconv.FormatInt(pos, 10), row.Timestamp.Format(time.RFC3339Nano))
	}
	u := c.usage("qwen", modelName(row.Provider), row.Model, id, row.Timestamp, t)
	// The recorder leaves unreported sides absent on partial responses.
	u.InputTokens = v.PromptTokenCount
	u.CachedTokens = v.CachedContentTokenCount
	if v.CandidatesTokenCount == nil && t.Output == 0 {
		u.OutputTokens = nil
	}
	u.Requests = new(int64(1))
	if n := v.ThoughtsTokenCount; n > 0 && n <= t.Output {
		u.ReasoningTokens = new(n)
	}
	return &u
}
