package collector

import (
	"encoding/json"
	"time"

	"shihen/internal/domain"
)

// Pi stores cache reads and writes separately. Its output count includes reasoning.
func (c *checkpoint) pi(line []byte, from time.Time) *domain.Usage {
	var e struct {
		Type, ID  string
		Timestamp time.Time
		Message   struct {
			Role, Provider, Model, ResponseID, StopReason string
			Usage                                         *struct {
				Input, Output, CacheRead, CacheWrite int64
				Reasoning                            *int64
			}
		}
	}
	if json.Unmarshal(line, &e) != nil {
		return nil
	}
	if e.Type == "session" && e.ID != "" {
		c.Session = c.hash("session", e.ID)
		return nil
	}
	m := e.Message
	v := m.Usage
	if e.Type != "message" || m.Role != "assistant" || m.StopReason == "error" || v == nil || e.Timestamp.Before(from) || v.Input < 0 || v.CacheRead < 0 || v.CacheWrite < 0 || v.Input > 1e12 || v.CacheRead > 1e12 || v.CacheWrite > 1e12 {
		return nil
	}
	t := tokens{Input: v.Input + v.CacheRead + v.CacheWrite, Cached: v.CacheRead, Output: v.Output}
	if !t.valid() || t == (tokens{}) {
		return nil
	}
	var id string
	switch {
	case m.ResponseID != "":
		id = c.hash("response", m.Provider, m.ResponseID)
	case e.ID != "":
		id = c.hash(c.Session, e.ID)
	default:
		return nil
	}
	u := c.usage("pi", modelName(m.Provider), m.Model, id, e.Timestamp, t)
	u.Requests = new(int64(1))
	if n := v.Reasoning; n != nil && *n >= 0 && *n <= t.Output {
		u.ReasoningTokens = n
	}
	if v.CacheWrite > 0 {
		u.CacheWriteTokens = new(v.CacheWrite)
	}
	return &u
}
