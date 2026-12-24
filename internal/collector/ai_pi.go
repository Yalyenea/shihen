package collector

import (
	"encoding/json"
	"math"
	"path/filepath"
	"strings"
	"time"

	"shihen/internal/domain"
)

func piAgentDir(home, dir string) string {
	if dir == "~" {
		return home
	}
	if rest, ok := strings.CutPrefix(filepath.ToSlash(dir), "~/"); ok {
		return filepath.Join(home, rest)
	}
	return filepath.Clean(dir)
}

type piUsage struct {
	Input, Output, CacheRead, CacheWrite int64
	Reasoning                            *int64
	Cost                                 struct{ Total json.RawMessage }
}

// Pi stores model replies and tool usage in message.usage, but records
// summary generation and standalone usage (e.g. cache warming) at the root.
func (c *checkpoint) pi(agent string, line []byte, from time.Time) *domain.Usage {
	var e struct {
		Type, ID, Provider, Model           string
		InheritedThroughEntryID, StopReason string
		Timestamp                           time.Time
		Usage                               *piUsage
		Message                             struct {
			Role, Provider, Model, ResponseID, StopReason string
			Usage                                         *piUsage
		}
	}
	if json.Unmarshal(line, &e) != nil {
		return nil
	}
	if e.Type == "session" && e.ID != "" {
		c.Session = c.hash("session", e.ID)
		c.InheritedUntil = ""
		if agent == "omp" && e.InheritedThroughEntryID != "" {
			c.InheritedUntil = c.hash("inherited", e.InheritedThroughEntryID)
		}
		return nil
	}
	// A fork with reset spend carries an exact copy of the parent's prefix.
	if c.InheritedUntil != "" {
		if c.hash("inherited", e.ID) == c.InheritedUntil {
			c.InheritedUntil = ""
		}
		return nil
	}
	if e.Timestamp.IsZero() || e.Timestamp.Before(from) {
		return nil
	}

	v, provider, model := e.Usage, e.Provider, e.Model
	assistant := false
	switch e.Type {
	case "message":
		m := e.Message
		assistant = m.Role == "assistant"
		// OMP tasks include their child sessions' totals. Count the child
		// transcripts once instead of adding the task roll-up as well.
		if (!assistant && (agent != "pi" || m.Role != "toolResult")) || m.StopReason == "error" {
			return nil
		}
		v, provider, model = m.Usage, m.Provider, m.Model
	case "model_usage":
		if agent != "omp" || e.StopReason == "error" {
			return nil
		}
	case "usage", "compaction", "branch_summary":
		// A summary can aggregate several calls. Neither the context size
		// nor the preceding assistant's model is evidence of its usage.
		if agent != "pi" {
			return nil
		}
	default:
		return nil
	}
	if v == nil || v.Input < 0 || v.CacheRead < 0 || v.CacheWrite < 0 || v.Input > 1e12 || v.CacheRead > 1e12 || v.CacheWrite > 1e12 {
		return nil
	}
	t := tokens{Input: v.Input + v.CacheRead + v.CacheWrite, Cached: v.CacheRead, Output: v.Output}
	if !t.valid() || t == (tokens{}) {
		return nil
	}
	var id string
	switch {
	case assistant && e.Message.ResponseID != "":
		id = c.hash("response", provider, e.Message.ResponseID)
	case e.ID != "":
		id = c.hash(c.Session, e.ID)
	default:
		return nil
	}
	u := c.usage(agent, modelName(provider), model, id, e.Timestamp, t)
	if assistant || e.Type == "model_usage" {
		u.Requests = new(int64(1))
	}
	if n := v.Reasoning; n != nil && *n >= 0 && *n <= t.Output {
		u.ReasoningTokens = n
	}
	if v.CacheWrite > 0 {
		u.CacheWriteTokens = new(v.CacheWrite)
	}
	// Missing or invalid cost metadata must not discard valid token counts.
	var cost *float64
	if len(v.Cost.Total) != 0 && json.Unmarshal(v.Cost.Total, &cost) == nil && cost != nil && *cost >= 0 && *cost < math.MaxInt64/1e6 {
		u.EstimatedUSDMicros = new(int64(math.Round(*cost * 1e6)))
	}
	return &u
}
