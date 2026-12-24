package collector

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"math"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"shihen/internal/domain"
)

type usageDocument struct {
	dir     string
	pattern string
	parse   func(*json.Decoder, *checkpoint, time.Time) ([]domain.Usage, error)
}

func newCline() source {
	return newUsageDocuments("cline", func(home string) []usageDocument {
		sessions := strings.TrimSpace(os.Getenv("CLINE_SESSION_DATA_DIR"))
		if sessions == "" {
			data := strings.TrimSpace(os.Getenv("CLINE_DATA_DIR"))
			if data == "" {
				dir := strings.TrimSpace(os.Getenv("CLINE_DIR"))
				if dir == "" {
					dir = filepath.Join(home, ".cline")
				}
				data = filepath.Join(dir, "data")
			}
			sessions = filepath.Join(data, "sessions")
		}
		docs := []usageDocument{{sessions, "*/*.messages.json", clineSDK}}
		legacy := func(editor string) {
			tasks := filepath.Join(editor, "User", "globalStorage", "saoudrizwan.claude-dev", "tasks")
			docs = append(docs, usageDocument{tasks, "*/ui_messages.json", clineLegacy})
		}
		if config, err := os.UserConfigDir(); err == nil {
			legacy(filepath.Join(config, "Code"))
		}
		legacy(filepath.Join(home, ".vscode-server", "data"))
		return docs
	})
}

// Cline and Amp rewrite whole JSON snapshots rather than appending lines.
// Persist just the file stamp and salt. A replay of a changed document
// revises the same request IDs, including a partially completed last turn.
func newUsageDocuments(agent string, sources func(string) []usageDocument) source {
	id := "ai:" + agent
	return source{id, func(ctx context.Context, resume []domain.Cursor, emit func(domain.Event) error) error {
		home, err := os.UserHomeDir()
		if err != nil {
			return waitStatus(ctx, emit, status(id, "usage", domain.Unsupported))
		}
		s := newScanner(agent, home, resume)
		docs := sources(home)
		h := health{}
		return poll(ctx, 15*time.Second, func() error {
			from := startDay(time.Now()).AddDate(0, 0, -89)
			st := status(id, "usage", domain.Unsupported)
			st.Detail = "no_sessions"
			for _, doc := range docs {
				var sendErr error
				found, err := s.readDocuments(ctx, doc, from, func(e domain.Event) error { sendErr = emit(e); return sendErr })
				if sendErr != nil {
					return sendErr
				}
				if ctx.Err() != nil {
					return nil
				}
				switch {
				case errors.Is(err, os.ErrPermission):
					st = usageDenied(id)
				case err != nil && !errors.Is(err, os.ErrNotExist):
					st = status(id, "usage", domain.Error)
					st.Detail = "session_read"
				case found && st.State == domain.Unsupported:
					st = status(id, "usage", domain.Active)
				}
			}
			return h.report(emit, st)
		})
	}}
}

func (s *scanner) readDocuments(ctx context.Context, d usageDocument, from time.Time, emit func(domain.Event) error) (bool, error) {
	stat, err := os.Lstat(d.dir)
	if err != nil || !stat.IsDir() {
		return false, err
	}
	root, err := os.OpenRoot(d.dir)
	if err != nil {
		return false, err
	}
	defer root.Close()
	var firstErr error
	found := false
	err = fs.WalkDir(root.FS(), ".", func(rel string, entry fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			firstErr = err
			return nil
		}
		if rel == "." {
			return nil
		}
		if entry.IsDir() {
			if strings.Count(rel, "/") >= strings.Count(d.pattern, "/") {
				return filepath.SkipDir
			}
			return nil
		}
		matched, _ := path.Match(d.pattern, rel)
		if !matched || !entry.Type().IsRegular() {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			firstErr = err
			return nil
		}
		if !info.Mode().IsRegular() || info.ModTime().Before(from) {
			return nil
		}
		found = true
		path := filepath.Join(d.dir, rel)
		if sameStamp(s.scanned[path], info) {
			return nil
		}
		c := checkpoint{Salt: s.salt}
		key := c.hash(s.source, path)
		cur := s.cursors[key]
		c.File = c.hash(strconv.FormatInt(info.ModTime().UnixNano(), 10))
		c.UsageVersion = 1
		generation, err := json.Marshal(c)
		if err != nil {
			return err
		}
		if s.scanned[path] == nil && cur.Position == info.Size() && cur.Generation == string(generation) {
			s.scanned[path] = info
			return nil
		}
		rows, err := d.read(root, filepath.FromSlash(rel), info, &c, from)
		if err != nil {
			firstErr = err
			return nil
		}
		cur = domain.Cursor{Source: s.source, StreamHash: key, Generation: string(generation), UpdatedMS: time.Now().UnixMilli()}
		for {
			n := min(len(rows), 256)
			if n == len(rows) {
				cur.Position = info.Size()
			}
			page := domain.AIPage{Usage: rows[:n:n], Cursors: []domain.Cursor{cur}}
			if err := emit(domain.Event{AI: &page}); err != nil {
				return err
			}
			rows = rows[n:]
			if len(rows) == 0 {
				break
			}
		}
		s.cursors[key] = cur
		s.scanned[path] = info
		return nil
	})
	if err != nil {
		return found, err
	}
	return found, firstErr
}

func (d usageDocument) read(root *os.Root, rel string, info os.FileInfo, c *checkpoint, from time.Time) ([]domain.Usage, error) {
	f, err := root.OpenFile(rel, transcriptFlags, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	actual, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !os.SameFile(actual, info) {
		return nil, os.ErrInvalid
	}
	c.Session = c.hash("session", filepath.Base(filepath.Dir(rel)))
	return d.parse(json.NewDecoder(io.LimitReader(f, info.Size())), c, from)
}

type clineMetrics struct {
	InputTokens, OutputTokens, CacheReadTokens, CacheWriteTokens int64
	Cost                                                         *float64
}

func (m clineMetrics) usage(c *checkpoint, id, provider, model string, ts int64, from time.Time) *domain.Usage {
	if id == "" || ts < from.UnixMilli() || ts >= 1e15 {
		return nil
	}
	t := tokens{Input: m.InputTokens, Output: m.OutputTokens, Cached: m.CacheReadTokens}
	if !t.valid() || t == (tokens{}) || m.CacheWriteTokens < 0 || m.CacheWriteTokens > m.InputTokens-m.CacheReadTokens {
		return nil
	}
	if _, suffix, ok := strings.Cut(model, "/"); ok {
		model = suffix
	}
	u := c.usage("cline", modelName(provider), model, c.hash(c.Session, id), time.UnixMilli(ts), t)
	if m.CacheWriteTokens > 0 {
		u.CacheWriteTokens = new(m.CacheWriteTokens)
	}
	if m.Cost != nil && *m.Cost > 0 && *m.Cost < math.MaxInt64/1e6 {
		u.EstimatedUSDMicros = new(int64(math.Round(*m.Cost * 1e6)))
	}
	return &u
}

// SDK metrics are summed at the end of a turn and include both cache
// components in inputTokens. One turn can include several API requests.
func clineSDK(dec *json.Decoder, c *checkpoint, from time.Time) ([]domain.Usage, error) {
	var doc struct {
		SessionID string
		Messages  []struct {
			ID, Role  string
			TS        int64
			ModelInfo struct{ ID, Provider string }
			Metrics   *clineMetrics
		}
	}
	if err := dec.Decode(&doc); err != nil {
		return nil, err
	}
	if doc.SessionID == "" {
		return nil, nil
	}
	c.Session = c.hash("session", doc.SessionID)
	var rows []domain.Usage
	for _, m := range doc.Messages {
		if m.Role != "assistant" || m.Metrics == nil {
			continue
		}
		if u := m.Metrics.usage(c, m.ID, m.ModelInfo.Provider, m.ModelInfo.ID, m.TS, from); u != nil {
			rows = append(rows, *u)
		}
	}
	return rows, nil
}

// Classic VS Code logs store disjoint input/cache buckets in an encoded
// api_req_started payload. No conversation or tool history is required.
func clineLegacy(dec *json.Decoder, c *checkpoint, from time.Time) ([]domain.Usage, error) {
	opening, err := dec.Token()
	if err != nil {
		return nil, err
	}
	if opening != json.Delim('[') {
		return nil, os.ErrInvalid
	}
	var rows []domain.Usage
	for dec.More() {
		var event struct {
			Type, Say, Text string
			TS              int64
			ModelInfo       struct{ ProviderID, ModelID string }
		}
		if err := dec.Decode(&event); err != nil {
			return nil, err
		}
		if event.Type != "say" || event.Say != "api_req_started" {
			continue
		}
		var p struct {
			TokensIn, TokensOut, CacheReads, CacheWrites int64
			Cost                                         *float64
		}
		if json.Unmarshal([]byte(event.Text), &p) != nil || p.TokensIn < 0 || p.TokensIn > 1e12 || p.CacheReads < 0 || p.CacheReads > 1e12 || p.CacheWrites < 0 || p.CacheWrites > 1e12 {
			continue
		}
		m := clineMetrics{p.TokensIn + p.CacheReads + p.CacheWrites, p.TokensOut, p.CacheReads, p.CacheWrites, p.Cost}
		if u := m.usage(c, strconv.FormatInt(event.TS, 10), event.ModelInfo.ProviderID, event.ModelInfo.ModelID, event.TS, from); u != nil {
			u.Requests = new(int64(1))
			rows = append(rows, *u)
		}
	}
	_, err = dec.Token()
	return rows, err
}
