package collector

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"time"

	"shihen/internal/domain"
)

type checkpoint struct {
	Salt, File     string
	Session        string  `json:",omitempty"`
	Model          string  `json:",omitempty"`
	Total          *tokens `json:",omitempty"`
	Epoch          int     `json:",omitempty"`
	UsageVersion   int     `json:",omitempty"`
	Native         bool    `json:",omitempty"`
	ZstdComplete   bool    `json:",omitempty"`
	ReplayUntil    int64   `json:",omitempty"`
	InheritedUntil string  `json:",omitempty"`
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
	if agent == "claude" {
		model = claudeModel(model)
	} else {
		model = modelName(model)
	}
	return domain.Usage{
		AIGroup: domain.AIGroup{Source: "ai:" + agent, Provider: provider, Account: "local", Agent: agent, Model: model},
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

// Large tool responses and messages often contain images. Identify their
// enclosing record before copying the body. If an early field is incomplete
// the normal parser still gets the line, including reordered usage records.
func unmeteredCodexLine(prefix []byte) bool {
	d := json.NewDecoder(bytes.NewReader(prefix[:min(len(prefix), 1024)]))
	if tok, _ := d.Token(); tok != json.Delim('{') {
		return false
	}
	payload, event := false, false
	for d.More() {
		key, err := d.Token()
		if err != nil {
			return false
		}
		value, err := d.Token()
		if err != nil {
			return false
		}
		if key == "payload" && event && value == json.Delim('{') {
			payload = true
			continue
		}
		if _, nested := value.(json.Delim); nested {
			return false
		}
		if key == "type" {
			if payload {
				return value == "agent_message" || value == "user_message" || value == "exec_command_end"
			}
			if value == "response_item" {
				return true
			}
			event = value == "event_msg"
		}
	}
	return false
}

// Only typed accounting fields are projected. Unknown subtrees (including
// message content and tool arguments) are skipped by the JSON decoder.
func (c *checkpoint) codex(line []byte, from time.Time, pos int64, page *domain.AIPage) *domain.Usage {
	// Most of a rollout consists of tool output and messages. Skip decoding
	// those large lines unless they can contain an accounting or context record.
	if !bytes.Contains(line, []byte(`"token_count"`)) && !bytes.Contains(line, []byte(`"token_usage_record"`)) &&
		!bytes.Contains(line, []byte(`"session_meta"`)) && !bytes.Contains(line, []byte(`"turn_context"`)) {
		return nil
	}
	var e struct {
		Type      string
		Timestamp time.Time
		Payload   struct {
			Type, Model string
			ResponseID  string `json:"response_id"`
			SessionID   string `json:"session_id"`
			Usage       *struct {
				tokens
				Reasoning *int64 `json:"reasoning_output_tokens"`
			} `json:"usage"`
			Limits limits `json:"rate_limits"`
			Info   struct {
				Total *tokens `json:"total_token_usage"`
				Last  *tokens `json:"last_token_usage"`
			}
		}
	}
	if json.Unmarshal(line, &e) != nil {
		return nil
	}
	p := e.Payload
	switch e.Type {
	case "session_meta":
		var meta struct{ Payload struct{ ID string } }
		if json.Unmarshal(line, &meta) == nil && meta.Payload.ID != "" {
			session := c.hash("session", meta.Payload.ID)
			if session != c.Session {
				c.Session, c.Total, c.Model, c.Epoch, c.Native = session, nil, "", 0, false
			}
		}
		return nil
	case "turn_context":
		c.Model = modelName(p.Model)
		return nil
	case "token_usage_record":
		if p.ResponseID == "" || p.Usage == nil || p.Usage.tokens == (tokens{}) || !p.Usage.valid() || e.Timestamp.IsZero() {
			return nil
		}
		c.Native = true
		if e.Timestamp.Before(from) {
			return nil
		}
		u := c.usage("codex", "openai", cmp.Or(p.Model, c.Model), c.hash("response", p.ResponseID), e.Timestamp, p.Usage.tokens)
		if p.SessionID != "" {
			u.SessionHash = new(c.hash("session", p.SessionID))
		}
		if n := p.Usage.Reasoning; n != nil && *n >= 0 && *n <= p.Usage.Output {
			u.ReasoningTokens = n
		}
		u.Requests = new(int64(1))
		return &u
	case "event_msg":
		if p.Type != "token_count" {
			return nil
		}
	default:
		return nil
	}
	if !e.Timestamp.Before(from) {
		for _, q := range p.Limits.quotas(e.Timestamp) {
			i := slices.IndexFunc(page.Quotas, func(v domain.Quota) bool { return v.Scope == q.Scope && v.AtMS == q.AtMS })
			if i < 0 {
				page.Quotas = append(page.Quotas, q)
			} else {
				page.Quotas[i] = q
			}
		}
	}
	// Native rollouts also emit cumulative counters. Only reconstruct their
	// old keys while replacing previously imported rows.
	if c.Native && pos >= c.ReplayUntil {
		return nil
	}
	var delta tokens
	var id string
	switch {
	case p.Info.Total != nil:
		n := *p.Info.Total
		if !n.valid() || n == (tokens{}) {
			return nil
		}
		delta = n
		prev := c.Total
		c.Total = &n
		if prev != nil {
			delta = tokens{n.Input - prev.Input, n.Cached - prev.Cached, n.Output - prev.Output}
			if !delta.valid() {
				c.Epoch++
				return nil
			}
		}
		id = c.hash(c.Session, fmt.Sprint(c.Epoch), fmt.Sprint(n))
	case p.Info.Last != nil:
		delta = *p.Info.Last
		if !delta.valid() {
			return nil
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
		return nil
	}
	if e.Timestamp.Before(from) || !delta.valid() || delta == (tokens{}) {
		return nil
	}
	if c.Native {
		page.ReplacedCodexIDs = append(page.ReplacedCodexIDs, id)
		return nil
	}
	u := c.usage("codex", "openai", c.Model, id, e.Timestamp, delta)
	if p.Info.Last != nil && *p.Info.Last == delta {
		u.Requests = new(int64(1))
	}
	return &u
}

func (c *checkpoint) assistant(agent string, line []byte, from time.Time) *domain.Usage {
	var e struct {
		Type, SessionID, RequestID, UUID, Model string
		IsAPIErrorMessage                       bool
		Timestamp                               time.Time
		Message                                 struct {
			ID, Model string
			Usage     *struct {
				RequestID string `json:"request_id"`
				Input     *int64 `json:"input_tokens"`
				Output    *int64 `json:"output_tokens"`
				Read      int64  `json:"cache_read_input_tokens"`
				Write     int64  `json:"cache_creation_input_tokens"`
			}
		}
	}
	if json.Unmarshal(line, &e) != nil || e.Type != "assistant" || e.Timestamp.Before(from) {
		return nil
	}
	m := e.Message
	v := m.Usage
	qoder := agent == "qoder" || agent == "qoder-cn"
	if e.IsAPIErrorMessage || v == nil || v.Input == nil || v.Output == nil {
		return nil
	}
	if *v.Input < 0 || *v.Input > 1e12 || v.Read < 0 || v.Read > 1e12 || v.Write < 0 || v.Write > 1e12 {
		return nil
	}
	provider := "anthropic"
	t := tokens{*v.Input + v.Read + v.Write, v.Read, *v.Output}
	if qoder {
		// Qoder reports total input including cache reads.
		provider = agent
		t.Input = *v.Input
		m.Model = cmp.Or(m.Model, e.Model)
		e.RequestID = cmp.Or(v.RequestID, e.RequestID, m.ID, e.UUID)
		m.ID = ""
	}
	if m.ID == "" && e.RequestID == "" {
		return nil
	}
	if !t.valid() || t == (tokens{}) {
		return nil
	}
	if e.SessionID != "" {
		c.Session = c.hash("session", e.SessionID)
	}
	u := c.usage(agent, provider, m.Model, c.hash("request", e.RequestID, m.ID), e.Timestamp, t)
	u.Requests = new(int64(1))
	if v.Write > 0 {
		u.CacheWriteTokens = new(v.Write)
	}
	return &u
}
