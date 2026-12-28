package collector

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo/plugins/sqlite"
	"shihen/internal/domain"
)

type openCodeCursor struct {
	agent       string
	FullHistory bool              `json:"full_history"`
	Salt        string            `json:"salt"`
	LastCreated int64             `json:"last_created"`
	LastID      string            `json:"last_id"`
	Pending     map[string]string `json:"pending"`
}

func (c openCodeCursor) hash(values ...string) string {
	h := sha256.New()
	h.Write([]byte(c.Salt))
	for _, v := range values {
		fmt.Fprintf(h, "%d:", len(v))
		h.Write([]byte(v))
	}
	return hex.EncodeToString(h.Sum(nil))
}

// newOpenCode reads assistant token accounting incrementally from ~/.local/share/opencode/opencode.db.
func newOpenCode() usageSource {
	return newMessageDB("opencode", func(home string) string {
		return filepath.Join(home, ".local", "share", "opencode", "opencode.db")
	})
}

// Kilo's CLI and local IDE sessions use OpenCode's message schema.
func newMessageDB(agent string, path func(string) string) usageSource {
	id := "ai:" + agent
	refresh := make(usageRefresh, 1)
	return refresh.source(id, func(ctx context.Context, resume []domain.Cursor, emit func(domain.Event) error) error {
		home, err := os.UserHomeDir()
		if err != nil {
			return waitStatus(ctx, emit, status(id, "usage", domain.Unsupported))
		}
		dbPath := path(home)
		cur := restoreMessageCursor(agent, resume)
		var seen dbStamp
		h := health{}

		return refresh.poll(ctx, 10*time.Second, func() error {
			info, err := os.Lstat(dbPath)
			if err != nil {
				seen = dbStamp{}
				if errors.Is(err, os.ErrNotExist) {
					st := status(id, "usage", domain.Unsupported)
					st.Detail = "no_sessions"
					return h.report(emit, st)
				}
				if errors.Is(err, os.ErrPermission) {
					return h.report(emit, usageDenied(id))
				}
				st := status(id, "usage", domain.Error)
				st.Detail = agent + "_stat"
				return h.report(emit, st)
			}
			if !info.Mode().IsRegular() {
				return h.report(emit, status(id, "usage", domain.Unsupported))
			}

			fromMS := usageStart.UnixMilli()
			wal, walErr := os.Stat(dbPath + "-wal")
			stamp := dbStamp{info, wal, fromMS}
			cacheable := walErr == nil || errors.Is(walErr, os.ErrNotExist)
			if cacheable && seen.matches(stamp) {
				return h.report(emit, status(id, "usage", domain.Active))
			}
			seen = dbStamp{}
			if err := scanOpenCodeDB(ctx, dbPath, fromMS, &cur, emit); err != nil {
				st := status(id, "usage", domain.Error)
				st.Detail = agent + "_read"
				return h.report(emit, st)
			}
			if cacheable {
				seen = stamp
			}
			return h.report(emit, status(id, "usage", domain.Active))
		})
	})
}

func restoreMessageCursor(agent string, resume []domain.Cursor) openCodeCursor {
	for _, c := range resume {
		if c.Source != "ai:"+agent || c.StreamHash != agent+":messages" {
			continue
		}
		var saved openCodeCursor
		if json.Unmarshal([]byte(c.Generation), &saved) == nil && len(saved.Salt) == 32 {
			if saved.Pending == nil {
				saved.Pending = make(map[string]string)
			}
			if !saved.FullHistory {
				return openCodeCursor{agent: agent, FullHistory: true, Salt: saved.Salt, Pending: map[string]string{}}
			}
			saved.agent = agent
			return saved
		}
	}
	var salt [16]byte
	_, _ = rand.Read(salt[:])
	return openCodeCursor{agent: agent, FullHistory: true, Salt: hex.EncodeToString(salt[:]), Pending: make(map[string]string)}
}

func (cur *openCodeCursor) publish(next openCodeCursor, page domain.AIPage, emit func(domain.Event) error) error {
	gen, err := json.Marshal(next)
	if err != nil {
		return err
	}
	page.Cursors = []domain.Cursor{{
		Source: "ai:" + cur.agent, StreamHash: cur.agent + ":messages", Generation: string(gen),
		Position: next.LastCreated, UpdatedMS: time.Now().UnixMilli(),
	}}
	if err := emit(domain.Event{AI: &page}); err != nil {
		return err
	}
	*cur = next
	return nil
}

func scanOpenCodeDB(ctx context.Context, dbPath string, fromMS int64, cur *openCodeCursor, emit func(domain.Event) error) error {
	db, err := sqlite.Open(ctx, dbPath, sqlite.OpenOptions{ReadOnly: true, BusyTimeout: time.Second})
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()

	// An assistant message can acquire tokens in place after newer messages
	// have arrived. Recheck just the unfinished IDs, dropping deleted or
	// expired messages without moving the creation cursor backwards.
	if len(cur.Pending) > 0 {
		ids, err := json.Marshal(cur.Pending)
		if err != nil {
			return err
		}
		rows, err := db.Query(ctx, `SELECT id,session_id,time_created,data FROM message
   WHERE id IN (SELECT key FROM json_each(?)) AND time_created>=?`, string(ids), fromMS)
		if err != nil {
			return err
		}
		next := *cur
		next.Pending = make(map[string]string)
		var page domain.AIPage
		for _, r := range rows.Values {
			if err := next.consume(r, &page); err != nil {
				return err
			}
		}
		if !maps.Equal(cur.Pending, next.Pending) {
			if err := cur.publish(next, page, emit); err != nil {
				return err
			}
		}
	}
	for ctx.Err() == nil {
		rows, err := db.Query(ctx, `SELECT id, session_id, time_created, data FROM message
   WHERE time_created >= ? AND (time_created,id) > (?,?)
   ORDER BY time_created ASC, id ASC LIMIT 256`, fromMS, cur.LastCreated, cur.LastID)
		if err != nil {
			return err
		}
		if len(rows.Values) == 0 {
			return nil
		}

		var page domain.AIPage
		next := *cur
		next.Pending = make(map[string]string, len(cur.Pending))
		maps.Copy(next.Pending, cur.Pending)
		for _, r := range rows.Values {
			if err := next.consume(r, &page); err != nil {
				return err
			}
			next.LastCreated, next.LastID = r[2].(int64), r[0].(string)
		}
		if err := cur.publish(next, page, emit); err != nil {
			return err
		}
		if len(rows.Values) < 256 {
			return nil
		}
	}
	return ctx.Err()
}

func (cur *openCodeCursor) consume(row []any, page *domain.AIPage) error {
	id, ok1 := row[0].(string)
	sessID, ok2 := row[1].(string)
	created, ok3 := row[2].(int64)
	raw, ok4 := row[3].(string)
	if !ok1 || !ok2 || !ok3 || !ok4 {
		return errors.New("invalid OpenCode message row")
	}
	var m struct {
		Role       string                             `json:"role"`
		ProviderID string                             `json:"providerID"`
		ModelID    string                             `json:"modelID"`
		Error      json.RawMessage                    `json:"error"`
		Time       struct{ Created, Completed int64 } `json:"time"`
		Tokens     *struct {
			Input     int64 `json:"input"`
			Output    int64 `json:"output"`
			Reasoning int64 `json:"reasoning"`
			Cache     struct {
				Read  int64 `json:"read"`
				Write int64 `json:"write"`
			} `json:"cache"`
		} `json:"tokens"`
	}
	if json.Unmarshal([]byte(raw), &m) != nil || m.Role != "assistant" {
		return nil
	}
	t := m.Tokens
	unfinished := m.Time.Completed == 0 && (len(m.Error) == 0 || string(m.Error) == "null")
	if t == nil || (t.Input == 0 && t.Output == 0 && t.Reasoning == 0 && t.Cache.Read == 0 && t.Cache.Write == 0) {
		if unfinished {
			cur.Pending[id] = "waiting"
		}
		return nil
	}
	for _, n := range []int64{t.Input, t.Output, t.Reasoning, t.Cache.Read, t.Cache.Write} {
		if n < 0 || n > 1e12 {
			return nil
		}
	}
	if unfinished && m.Time.Created > 0 {
		// Streaming counters can be nonzero before the final update.
		cur.Pending[id] = cur.hash(fmt.Sprint(*t))
	}
	inTotal := t.Input + t.Cache.Read + t.Cache.Write
	outTotal := t.Output + t.Reasoning
	provider := m.ProviderID
	if provider == "" {
		provider = cur.agent
	}
	if cur.agent == "kilo" {
		// Kilo Gateway IDs are vendor/model pairs.
		if _, name, ok := strings.Cut(m.ModelID, "/"); ok {
			m.ModelID = name
		}
		provider = modelName(provider)
	}
	u := domain.Usage{
		AIGroup: domain.AIGroup{
			Source:   "ai:" + cur.agent,
			Provider: provider,
			Account:  "local",
			Agent:    cur.agent,
			Model:    modelName(m.ModelID),
		},
		EventID:         cur.hash(cur.agent, id),
		AtMS:            created,
		SessionHash:     new(cur.hash("session", sessID)),
		InputTokens:     new(inTotal),
		CachedTokens:    new(t.Cache.Read),
		OutputTokens:    new(outTotal),
		ReasoningTokens: new(t.Reasoning),
		Requests:        new(int64(1)),
	}
	if t.Cache.Write > 0 {
		u.CacheWriteTokens = new(t.Cache.Write)
	}
	page.Usage = append(page.Usage, u)
	return nil
}
