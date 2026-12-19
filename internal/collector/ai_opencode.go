package collector

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"time"

	"github.com/egoist/mygo/plugins/sqlite"
	"shihen/internal/domain"
)

const (
	openCodeSource = "ai:opencode"
	openCodeStream = "opencode:messages"
)

type openCodeCursor struct {
	Salt        string `json:"salt"`
	LastCreated int64  `json:"last_created"`
	LastID      string `json:"last_id"`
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
func newOpenCode() source {
	return source{openCodeSource, func(ctx context.Context, resume []domain.Cursor, emit func(domain.Event) error) error {
		home, err := os.UserHomeDir()
		if err != nil {
			return waitStatus(ctx, emit, status(openCodeSource, "usage", domain.Unsupported))
		}
		dbPath := filepath.Join(home, ".local", "share", "opencode", "opencode.db")
		cur := restoreOpenCodeCursor(resume)
		h := health{}

		return poll(ctx, 10*time.Second, func() error {
			info, err := os.Stat(dbPath)
			if err != nil {
				if errors.Is(err, os.ErrNotExist) {
					st := status(openCodeSource, "usage", domain.Unsupported)
					st.Detail = "no_sessions"
					return h.report(emit, st)
				}
				if errors.Is(err, os.ErrPermission) {
					return h.report(emit, usageDenied(openCodeSource))
				}
				st := status(openCodeSource, "usage", domain.Error)
				st.Detail = "opencode_stat"
				return h.report(emit, st)
			}
			if info.IsDir() {
				return h.report(emit, status(openCodeSource, "usage", domain.Unsupported))
			}

			fromMS := startDay(time.Now()).AddDate(0, 0, -89).UnixMilli()
			if err := scanOpenCodeDB(ctx, dbPath, fromMS, &cur, emit); err != nil {
				st := status(openCodeSource, "usage", domain.Error)
				st.Detail = "opencode_read"
				return h.report(emit, st)
			}
			return h.report(emit, status(openCodeSource, "usage", domain.Active))
		})
	}}
}

func restoreOpenCodeCursor(resume []domain.Cursor) openCodeCursor {
	for _, c := range resume {
		if c.Source != openCodeSource || c.StreamHash != openCodeStream {
			continue
		}
		var saved openCodeCursor
		if json.Unmarshal([]byte(c.Generation), &saved) == nil && len(saved.Salt) == 32 {
			return saved
		}
	}
	var salt [16]byte
	_, _ = rand.Read(salt[:])
	return openCodeCursor{Salt: hex.EncodeToString(salt[:])}
}

func scanOpenCodeDB(ctx context.Context, dbPath string, fromMS int64, cur *openCodeCursor, emit func(domain.Event) error) error {
	db, err := sqlite.Open(ctx, dbPath, sqlite.OpenOptions{ReadOnly: true, BusyTimeout: time.Second})
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()

	since := max(cur.LastCreated, fromMS)
	for ctx.Err() == nil {
		rows, err := db.Query(ctx, `SELECT id, session_id, time_created, data FROM message
   WHERE (time_created > ? OR (time_created = ? AND id > ?))
   ORDER BY time_created ASC, id ASC LIMIT 256`, since, cur.LastCreated, cur.LastID)
		if err != nil {
			return err
		}
		if len(rows.Values) == 0 {
			return nil
		}

		var page domain.AIPage
		lastCreated := cur.LastCreated
		lastID := cur.LastID
		for _, r := range rows.Values {
			id, ok1 := r[0].(string)
			sessID, ok2 := r[1].(string)
			created, ok3 := r[2].(int64)
			raw, ok4 := r[3].(string)
			if !ok1 || !ok2 || !ok3 || !ok4 {
				continue
			}
			lastCreated = created
			lastID = id
			if u := parseOpenCodeMessage(cur, id, sessID, created, raw); u != nil {
				page.Usage = append(page.Usage, *u)
			}
		}

		nextCur := *cur
		nextCur.LastCreated = lastCreated
		nextCur.LastID = lastID
		gen, err := json.Marshal(nextCur)
		if err != nil {
			return err
		}
		page.Cursors = []domain.Cursor{{
			Source:     openCodeSource,
			StreamHash: openCodeStream,
			Generation: string(gen),
			Position:   lastCreated,
			UpdatedMS:  time.Now().UnixMilli(),
		}}
		if err := emit(domain.Event{AI: &page}); err != nil {
			return err
		}
		*cur = nextCur
		since = max(cur.LastCreated, fromMS)
		if len(rows.Values) < 256 {
			return nil
		}
	}
	return ctx.Err()
}

func parseOpenCodeMessage(cur *openCodeCursor, id, sessID string, created int64, raw string) *domain.Usage {
	var m struct {
		Role       string  `json:"role"`
		ProviderID string  `json:"providerID"`
		ModelID    string  `json:"modelID"`
		Cost       float64 `json:"cost"`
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
	if json.Unmarshal([]byte(raw), &m) != nil || m.Role != "assistant" || m.Tokens == nil {
		return nil
	}
	t := m.Tokens
	if t.Input < 0 || t.Output < 0 || t.Reasoning < 0 || t.Cache.Read < 0 || t.Cache.Write < 0 {
		return nil
	}
	inTotal := t.Input + t.Cache.Read + t.Cache.Write
	outTotal := t.Output + t.Reasoning
	if inTotal == 0 && outTotal == 0 {
		return nil
	}
	provider := m.ProviderID
	if provider == "" {
		provider = "opencode"
	}
	u := domain.Usage{
		AIGroup: domain.AIGroup{
			Source:   openCodeSource,
			Provider: provider,
			Account:  "local",
			Agent:    "opencode",
			Model:    modelName(m.ModelID),
		},
		EventID:         cur.hash("opencode", id),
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
	if m.Cost > 0 && !math.IsNaN(m.Cost) && !math.IsInf(m.Cost, 0) {
		u.CostUSDMicros = new(int64(math.Round(m.Cost * 1e6)))
		u.CostKind = new("reported")
	} else {
		estimate(&u, t.Cache.Write, 0)
	}
	return &u
}
