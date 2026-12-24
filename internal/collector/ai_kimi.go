package collector

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"shihen/internal/domain"
)

// Only the maintained Kimi Code CLI writes this layout. Never scan its
// credential files, imported exports or the archived Python CLI's logs.
func kimiFiles(home string, entries func(string) []os.DirEntry) []string {
	var files []string
	for _, workspace := range entries("sessions") {
		if !workspace.IsDir() {
			continue
		}
		base := filepath.Join("sessions", workspace.Name())
		for _, session := range entries(base) {
			if !session.IsDir() {
				continue
			}
			agents := filepath.Join(base, session.Name(), "agents")
			for _, agent := range entries(agents) {
				if !agent.IsDir() {
					continue
				}
				dir := filepath.Join(agents, agent.Name())
				for _, file := range entries(dir) {
					if file.Name() == "wire.jsonl" && file.Type().IsRegular() {
						files = append(files, filepath.Join(home, dir, file.Name()))
					}
				}
			}
		}
	}
	return files
}

func (c *checkpoint) kimi(line []byte, from time.Time, stream string, pos int64) *domain.Usage {
	var e struct {
		Type, Model string
		Time        int64
		Usage       struct {
			InputOther, InputCacheCreation, Output int64
			InputCacheRead                         *int64
			CacheReported                          *bool
		}
	}
	// Kimi Code's UsageAgentModel adds each usage.record once, including
	// auxiliary calls. step.end and status updates repeat those counters.
	if json.Unmarshal(line, &e) != nil || e.Type != "usage.record" || e.Time <= 0 || e.Time < from.UnixMilli() {
		return nil
	}
	v := e.Usage
	cached := int64(0)
	if v.InputCacheRead != nil {
		cached = *v.InputCacheRead
	}
	for _, n := range [...]int64{v.InputOther, v.InputCacheCreation, cached, v.Output} {
		if n < 0 || n > 1e12 {
			return nil
		}
	}
	t := tokens{Input: v.InputOther + v.InputCacheCreation + cached, Output: v.Output, Cached: cached}
	if !t.valid() || t == (tokens{}) {
		return nil
	}
	provider, model, ok := strings.Cut(e.Model, "/")
	if !ok {
		provider, model = "unknown", e.Model
	}
	// No response ID is persisted. Byte position distinguishes equal calls
	// made by the same agent in the same millisecond.
	id := c.hash(stream, strconv.FormatInt(pos, 10), strconv.FormatInt(e.Time, 10))
	u := c.usage("kimi", modelName(provider), model, id, time.UnixMilli(e.Time), t)
	u.Requests = new(int64(1))
	if v.InputCacheRead == nil || v.CacheReported != nil && !*v.CacheReported {
		u.CachedTokens = nil
	}
	if v.InputCacheCreation > 0 {
		u.CacheWriteTokens = new(v.InputCacheCreation)
	}
	return &u
}
