package collector

import (
	"bufio"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/egoist/mygo/plugins/sqlite"
	"shihen/internal/domain"
)

func newCopilot() usageSource { return newLedger("copilot", "COPILOT_HOME", scanCopilot) }

func scanCopilot(ctx context.Context, l *localLedger) error {
	root := filepath.Join(l.home, "session-state")
	entries, err := os.ReadDir(root)
	var failed error
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		failed = err
	}
	now := time.Now()
	full := now.Sub(l.discovered) >= time.Minute
	if full {
		clear(l.hot)
		l.discovered = now
	}
	for _, e := range entries {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if !e.IsDir() {
			continue
		}
		path := filepath.Join(root, e.Name(), "events.jsonl")
		if !full && !l.hot[path] {
			if _, known := l.scanned[path]; known {
				l.found = true
				continue
			}
		}
		info, err := os.Lstat(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			failed = err
			continue
		}
		if !info.Mode().IsRegular() || info.ModTime().Before(l.from) {
			continue
		}
		l.found = true
		l.hot[path] = now.Sub(info.ModTime()) < 10*time.Minute
		if sameStamp(l.scanned[path], info) {
			continue
		}
		if err := l.copilotLog(ctx, path, info, e.Name()); err != nil {
			failed = err
			continue
		}
		l.scanned[path] = info
	}
	err = l.database(ctx, filepath.Join(l.home, "session-store.db"), func(db *sqlite.DB) error { return l.copilotDB(ctx, db) })
	return cmp.Or(failed, err)
}

type copilotDetail struct {
	TokenType  string
	TokenCount int64
}
type copilotUsage struct {
	Model                                                                         string
	InputTokens, OutputTokens, CacheReadTokens, CacheWriteTokens, ReasoningTokens int64
	CopilotUsage                                                                  struct{ TokenDetails []copilotDetail }
}

func (v copilotUsage) record(c checkpoint, key string, at time.Time) *domain.Usage {
	if min(v.InputTokens, v.OutputTokens, v.CacheReadTokens, v.CacheWriteTokens, v.ReasoningTokens) < 0 ||
		max(v.InputTokens, v.OutputTokens, v.CacheReadTokens, v.CacheWriteTokens, v.ReasoningTokens) > 1e12 {
		return nil
	}
	// Prompt totals include cache reads and writes. Do not count output
	// reasoning twice. Some providers explicitly bill it separately.
	t := tokens{Input: v.InputTokens, Cached: v.CacheReadTokens, Output: v.OutputTokens}
	separate := v.ReasoningTokens > v.OutputTokens
	for _, detail := range v.CopilotUsage.TokenDetails {
		if detail.TokenType == "reasoning" && detail.TokenCount == v.ReasoningTokens {
			separate = true
		}
	}
	if separate {
		t.Output += v.ReasoningTokens
	}
	if t.Input < t.Cached+v.CacheWriteTokens || v.ReasoningTokens > t.Output || !t.valid() || t == (tokens{}) {
		return nil
	}
	u := c.usage("copilot", "github-copilot", v.Model, c.hash(c.Session, key), at, t)
	u.Requests = new(int64(1))
	if v.CacheWriteTokens > 0 {
		u.CacheWriteTokens = new(v.CacheWriteTokens)
	}
	if v.ReasoningTokens > 0 {
		u.ReasoningTokens = new(v.ReasoningTokens)
	}
	// The CLI's cost field is a request multiplier, not a USD amount.
	return &u
}

type copilotCursor struct {
	FullHistory bool
	Salt        string
	Log         bool
	File        string
}

func (l *localLedger) copilotOwner(key string) copilotCursor {
	var saved copilotCursor
	if cur, ok := l.cursors[key]; ok {
		_ = json.Unmarshal([]byte(cur.Generation), &saved)
	}
	return saved
}

func (l *localLedger) copilotCursor(key string, position int64, file string) domain.Cursor {
	data, _ := json.Marshal(copilotCursor{true, l.salt, file != "", file})
	return domain.Cursor{Source: l.source, StreamHash: key, Generation: string(data), Position: position, UpdatedMS: time.Now().UnixMilli()}
}

// Native events and the cross-session index use unrelated event IDs. Keep
// the first usable source per session, including after restarting Shihen.
func (l *localLedger) copilotLog(ctx context.Context, path string, info os.FileInfo, sid string) error {
	f, err := os.OpenFile(path, transcriptFlags, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	actual, err := f.Stat()
	if err != nil {
		return err
	}
	if !os.SameFile(info, actual) {
		return os.ErrInvalid
	}
	file, err := transcriptID(f, actual)
	if err != nil {
		return err
	}
	c := checkpoint{Salt: l.salt}
	c.Session = c.hash("session", sid)
	saved := l.copilotOwner(c.Session)
	if saved.Salt != "" && !saved.Log {
		return nil
	}
	var pos int64
	if n := l.cursors[c.Session].Position; saved.FullHistory && saved.File == file && n >= 0 && n <= info.Size() {
		pos = n
	}
	lines := bufio.NewReaderSize(io.NewSectionReader(f, pos, info.Size()-pos), 64<<10)
	var page domain.AIPage
	flush := func() error {
		if len(page.Usage) == 0 {
			return nil
		}
		page.Cursors = []domain.Cursor{l.copilotCursor(c.Session, pos, file)}
		err := l.emit(page)
		page = domain.AIPage{}
		return err
	}
	for ctx.Err() == nil {
		line, n, err := completeLine(lines)
		if err == io.EOF {
			return flush()
		}
		if err != nil {
			return err
		}
		pos += n
		var event struct {
			Type, ID  string
			Timestamp time.Time
			Data      struct{ Usage copilotUsage }
		}
		if json.Unmarshal(line, &event) != nil || event.Type != "session.usage_record" || event.ID == "" || event.Timestamp.Before(l.from) {
			continue
		}
		if u := event.Data.Usage.record(c, event.ID, event.Timestamp); u != nil {
			page.Usage = append(page.Usage, *u)
		}
		if len(page.Usage) >= 256 {
			if err := flush(); err != nil {
				return err
			}
		}
	}
	return ctx.Err()
}

func (l *localLedger) copilotDB(ctx context.Context, db *sqlite.DB) error {
	columns, err := db.Query(ctx, "SELECT name FROM pragma_table_info('assistant_usage_events')")
	if err != nil {
		return err
	}
	if len(columns.Values) == 0 {
		return nil
	}
	details, model := "NULL", "model"
	for _, row := range columns.Values {
		switch row[0] {
		case "token_details_json":
			details = "token_details_json"
		case "copilot_usage_model":
			model = "coalesce(nullif(copilot_usage_model,''),model)"
		}
	}
	c := checkpoint{Salt: l.salt}
	key := c.hash("session-store")
	var pos int64
	if l.copilotOwner(key).FullHistory {
		pos = l.cursors[key].Position
	}
	for {
		rows, err := db.Query(ctx, `SELECT id,session_id,`+model+`,
 input_tokens,output_tokens,cache_read_tokens,cache_write_tokens,reasoning_tokens,
 created_at,`+details+` FROM assistant_usage_events WHERE id>? ORDER BY id LIMIT 256`, pos)
		if err != nil {
			return err
		}
		var page domain.AIPage
		seen := map[string]bool{}
		for _, row := range rows.Values {
			id, ok := row[0].(int64)
			if !ok {
				return os.ErrInvalid
			}
			pos = id
			sid, _ := row[1].(string)
			stamp, _ := row[8].(string)
			at, err := time.Parse(time.RFC3339Nano, stamp)
			if err != nil {
				at, err = time.Parse(time.DateTime, stamp)
			}
			if sid == "" || err != nil || at.Before(l.from) {
				continue
			}
			c.Session = c.hash("session", sid)
			if l.copilotOwner(c.Session).Log {
				continue
			}
			var v copilotUsage
			v.Model, _ = row[2].(string)
			v.InputTokens, _ = row[3].(int64)
			v.OutputTokens, _ = row[4].(int64)
			v.CacheReadTokens, _ = row[5].(int64)
			v.CacheWriteTokens, _ = row[6].(int64)
			v.ReasoningTokens, _ = row[7].(int64)
			if raw, ok := row[9].(string); ok {
				_ = json.Unmarshal([]byte(raw), &v.CopilotUsage.TokenDetails)
			}
			if u := v.record(c, strconv.FormatInt(id, 10), at); u != nil {
				if !seen[c.Session] {
					page.Cursors = append(page.Cursors, l.copilotCursor(c.Session, 0, ""))
					seen[c.Session] = true
				}
				page.Usage = append(page.Usage, *u)
			}
		}
		if len(rows.Values) > 0 {
			page.Cursors = append(page.Cursors, l.copilotCursor(key, pos, ""))
			if err := l.emit(page); err != nil {
				return err
			}
		}
		if len(rows.Values) < 256 {
			return nil
		}
	}
}
