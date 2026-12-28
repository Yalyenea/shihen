package collector

import (
	"encoding/json"
	"io"
	"maps"
	"slices"
	"time"

	"shihen/internal/domain"
)

type codexWindow struct {
	Used    *float64 `json:"usedPercent"`
	Minutes int64    `json:"windowDurationMins"`
	Reset   int64    `json:"resetsAt"`
}

type codexLimits struct {
	ID                 string `json:"limitId"`
	Primary, Secondary codexWindow
}

// Only ask for rate limits. No chat thread or model turn is created, and
// the CLI handles its own authentication without exposing it to Shihen.
func codexQuotaFrames(in io.Writer, out io.Reader) []domain.Quota {
	dec := json.NewDecoder(out)
	call := func(req, id string, dst any) bool {
		if _, err := io.WriteString(in, req+"\n"); err != nil {
			return false
		}
		for {
			var msg struct {
				ID     json.RawMessage
				Method string
				Result json.RawMessage
				Error  *json.RawMessage
			}
			if dec.Decode(&msg) != nil {
				return false
			}
			if msg.Method != "" || string(msg.ID) != id {
				continue
			}
			return msg.Error == nil && len(msg.Result) > 0 && string(msg.Result) != "null" && (dst == nil || json.Unmarshal(msg.Result, dst) == nil)
		}
	}
	if !call(`{"method":"initialize","id":1,"params":{"clientInfo":{"name":"shihen","title":"Shihen","version":"1"}}}`, "1", nil) {
		return nil
	}
	if _, err := io.WriteString(in, `{"method":"initialized"}`+"\n"); err != nil {
		return nil
	}
	var reply struct {
		RateLimits          codexLimits
		RateLimitsByLimitID map[string]codexLimits
	}
	if !call(`{"method":"account/rateLimits/read","id":2}`, "2", &reply) {
		return nil
	}
	buckets := reply.RateLimitsByLimitID
	if len(buckets) == 0 {
		buckets = map[string]codexLimits{reply.RateLimits.ID: reply.RateLimits}
	}
	now := time.Now()
	var result []domain.Quota
	for _, id := range slices.Sorted(maps.Keys(buckets)) {
		b := buckets[id]
		v := limits{ID: id, Primary: window(b.Primary), Secondary: window(b.Secondary)}
		result = append(result, v.quotas(now)...)
	}
	return result
}
