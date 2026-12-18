package collector

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"time"

	"shihen/internal/domain"
)

type checkpoint struct {
	Salt, File, Session, Model string
	Total                      *tokens
	Epoch                      int
}

func (c *checkpoint) hash(values ...string) string {
	h := sha256.New()
	h.Write([]byte(c.Salt))
	for _, v := range values {
		fmt.Fprintf(h, "%d:", len(v))
		h.Write([]byte(v))
	}
	return hex.EncodeToString(h.Sum(nil))
}

var label = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,95}$`)

func modelName(name string) string {
	if !label.MatchString(name) {
		return "unknown"
	}
	return name
}

type tokens struct {
	Input  int64 `json:"input_tokens"`
	Cached int64 `json:"cached_input_tokens"`
	Output int64 `json:"output_tokens"`
}

func (t tokens) valid() bool {
	return t.Input >= 0 && t.Cached >= 0 && t.Output >= 0 && t.Input <= 1e12 && t.Output <= 1e12 && t.Cached <= t.Input
}

func (c *checkpoint) usage(agent, provider, model, id string, at time.Time, t tokens) domain.Usage {
	return domain.Usage{
		AIGroup: domain.AIGroup{Source: "ai:" + agent, Provider: provider, Account: "local", Agent: agent, Model: modelName(model)},
		EventID: id, AtMS: at.UnixMilli(), SessionHash: new(c.Session),
		InputTokens: new(t.Input), CachedTokens: new(t.Cached), OutputTokens: new(t.Output),
	}
}

type window struct {
	Used    *float64 `json:"used_percent"`
	Minutes int64    `json:"window_minutes"`
	Reset   int64    `json:"resets_at"`
}
type limits struct {
	ID                 string `json:"limit_id"`
	Primary, Secondary window
}

func (r limits) quotas(at time.Time) []domain.Quota {
	if r.ID == "" {
		r.ID = "codex"
	}
	if !label.MatchString(r.ID) {
		return nil
	}
	var result []domain.Quota
	for _, w := range []window{r.Primary, r.Secondary} {
		if w.Used == nil || *w.Used < 0 || *w.Used > 100 || w.Minutes <= 0 {
			continue
		}
		scope := fmt.Sprintf("%s:%dm", r.ID, w.Minutes)
		if (r.ID == "codex" || r.ID == "default") && w.Minutes == 10080 {
			scope = "weekly"
		}
		q := domain.Quota{Source: "ai:codex", Provider: "openai", Account: "local", Scope: scope, AtMS: at.UnixMilli(), UsedPct: w.Used, Capacity: new(100.0), Remaining: new(100 - *w.Used), Unit: new("percent")}
		if w.Reset > 0 && w.Reset < 1e12 {
			q.ResetMS = new(w.Reset * 1000)
		}
		result = append(result, q)
	}
	return result
}

// Only typed accounting fields are projected. Unknown subtrees (including
// message content and tool arguments) are skipped by the JSON decoder.
func (c *checkpoint) codex(line []byte, from time.Time, pos int64) (*domain.Usage, []domain.Quota) {
	var e struct {
		Type      string
		Timestamp time.Time
		Payload   struct {
			Type, Model string
			Limits      limits `json:"rate_limits"`
			Info        struct {
				Total *tokens `json:"total_token_usage"`
				Last  *tokens `json:"last_token_usage"`
			}
		}
	}
	if json.Unmarshal(line, &e) != nil {
		return nil, nil
	}
	p := e.Payload
	switch e.Type {
	case "session_meta":
		var meta struct{ Payload struct{ ID string } }
		if json.Unmarshal(line, &meta) == nil && meta.Payload.ID != "" {
			session := c.hash("session", meta.Payload.ID)
			if session != c.Session {
				c.Session, c.Total, c.Model, c.Epoch = session, nil, "", 0
			}
		}
		return nil, nil
	case "turn_context":
		c.Model = modelName(p.Model)
		return nil, nil
	case "event_msg":
		if p.Type != "token_count" {
			return nil, nil
		}
	default:
		return nil, nil
	}
	var q []domain.Quota
	if !e.Timestamp.Before(from) {
		q = p.Limits.quotas(e.Timestamp)
	}
	var delta tokens
	var id string
	switch {
	case p.Info.Total != nil:
		n := *p.Info.Total
		if !n.valid() || n == (tokens{}) {
			return nil, q
		}
		delta = n
		prev := c.Total
		c.Total = &n
		if prev != nil {
			delta = tokens{n.Input - prev.Input, n.Cached - prev.Cached, n.Output - prev.Output}
			if !delta.valid() {
				c.Epoch++
				return nil, q
			}
		}
		id = c.hash(c.Session, fmt.Sprint(c.Epoch), fmt.Sprint(n))
	case p.Info.Last != nil:
		delta = *p.Info.Last
		if !delta.valid() {
			return nil, q
		}
		// Advance the same baseline when a rollout temporarily omits totals.
		if c.Total == nil {
			c.Total = &tokens{}
		}
		c.Total.Input += delta.Input
		c.Total.Cached += delta.Cached
		c.Total.Output += delta.Output
		id = c.hash(c.Session, e.Timestamp.Format(time.RFC3339Nano), strconv.FormatInt(pos, 10))
	default:
		return nil, q
	}
	if e.Timestamp.Before(from) || !delta.valid() || delta == (tokens{}) {
		return nil, q
	}
	u := c.usage("codex", "openai", c.Model, id, e.Timestamp, delta)
	if p.Info.Last != nil && *p.Info.Last == delta {
		u.Requests = new(int64(1))
	}
	estimate(&u, 0, 0)
	return &u, q
}

func (c *checkpoint) assistant(agent string, line []byte, from time.Time) *domain.Usage {
	var e struct {
		Type, SessionID, RequestID, UUID, Model string
		Timestamp                               time.Time
		Message                                 struct {
			ID, Model string
			Usage     *struct {
				RequestID string `json:"request_id"`
				Input     *int64 `json:"input_tokens"`
				Output    *int64 `json:"output_tokens"`
				Read      int64  `json:"cache_read_input_tokens"`
				Write     int64  `json:"cache_creation_input_tokens"`
				Creation  struct {
					Hour int64 `json:"ephemeral_1h_input_tokens"`
				} `json:"cache_creation"`
			}
		}
	}
	if json.Unmarshal(line, &e) != nil || e.Type != "assistant" || e.Timestamp.Before(from) {
		return nil
	}
	m := e.Message
	v := m.Usage
	if v == nil || v.Input == nil || v.Output == nil {
		return nil
	}
	if *v.Input < 0 || *v.Input > 1e12 || v.Read < 0 || v.Read > 1e12 || v.Write < 0 || v.Write > 1e12 {
		return nil
	}
	provider := "anthropic"
	t := tokens{*v.Input + v.Read + v.Write, v.Read, *v.Output}
	if agent == "qoder" {
		// Qoder reports total input including cache reads. Some accounts
		// report credits alone with zero token counters.
		provider = "qoder"
		t.Input = *v.Input
		if t == (tokens{}) {
			return nil
		}
		m.Model = cmp.Or(m.Model, e.Model)
		e.RequestID = cmp.Or(v.RequestID, e.RequestID, m.ID, e.UUID)
		m.ID = ""
	}
	if m.ID == "" && e.RequestID == "" {
		return nil
	}
	if !t.valid() {
		return nil
	}
	if e.SessionID != "" {
		c.Session = c.hash("session", e.SessionID)
	}
	u := c.usage(agent, provider, m.Model, c.hash("request", e.RequestID, m.ID), e.Timestamp, t)
	u.Requests = new(int64(1))
	estimate(&u, v.Write, v.Creation.Hour)
	return &u
}
