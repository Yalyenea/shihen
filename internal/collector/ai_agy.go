package collector

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"shihen/internal/domain"

	"github.com/egoist/mygo/plugins/sqlite"
	"google.golang.org/protobuf/encoding/protowire"
)

const agySource = "ai:agy"

func newAgy() source {
	return source{agySource, func(ctx context.Context, resume []domain.Cursor, emit func(domain.Event) error) error {
		home, err := os.UserHomeDir()
		if err != nil {
			return waitStatus(ctx, emit, status(agySource, "usage", domain.Unsupported))
		}
		s := newScanner("agy", home, resume)
		dir := filepath.Join(home, ".gemini", "antigravity-cli", "conversations")
		seen := map[string]dbStamp{}
		hot := map[string]bool{}
		var fullAt time.Time
		h := health{}
		return s.pollUsage(ctx, home, 10*time.Second, emit, func() error {
			st := status(agySource, "usage", domain.Unsupported)
			st.Detail = "no_sessions"
			entries, err := os.ReadDir(dir)
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				return h.report(emit, agyError(err))
			}
			now := time.Now()
			full := now.Sub(fullAt) >= time.Minute
			if full {
				clear(hot)
				fullAt = now
			}
			// Index present -wal files from ReadDir to avoid Lstat on absent WALs.
			wals := make(map[string]os.DirEntry)
			for _, entry := range entries {
				if name := entry.Name(); strings.HasSuffix(name, ".db-wal") && entry.Type().IsRegular() {
					wals[name] = entry
				}
			}
			from := usageStart
			for _, entry := range entries {
				if ctx.Err() != nil {
					return nil
				}
				name := entry.Name()
				if !entry.Type().IsRegular() || filepath.Ext(name) != ".db" {
					continue
				}
				path := filepath.Join(dir, name)
				walEntry, hasWal := wals[name+"-wal"]
				if !full && !hot[path] && !hasWal {
					if _, known := seen[path]; known {
						if st.State == domain.Unsupported {
							st = status(agySource, "usage", domain.Active)
						}
						continue
					}
				}
				info, err := entry.Info()
				if err != nil {
					continue
				}
				mod := info.ModTime()
				var wal os.FileInfo
				var walErr error
				if hasWal {
					wal, walErr = walEntry.Info()
					if walErr == nil && wal.ModTime().After(mod) {
						mod = wal.ModTime()
					}
				}
				if mod.Before(from) {
					continue
				}
				if st.State == domain.Unsupported {
					st = status(agySource, "usage", domain.Active)
				}
				hot[path] = now.Sub(mod) < 10*time.Minute
				stamp := dbStamp{info, wal, from.UnixMilli()}
				cacheable := !hasWal || walErr == nil || errors.Is(walErr, os.ErrNotExist)
				if cacheable && seen[path].matches(stamp) {
					continue
				}
				page, err := s.scanAgy(ctx, path, from)
				if err != nil {
					st = agyError(err)
					continue
				}
				if len(page.Cursors) > 0 {
					if err := emit(domain.Event{AI: &page}); err != nil {
						return err
					}
					cur := page.Cursors[0]
					s.cursors[cur.StreamHash] = cur
				}
				if cacheable {
					seen[path] = stamp
				}
			}
			return h.report(emit, st)
		})
	}}
}

func agyError(err error) domain.Status {
	if errors.Is(err, os.ErrPermission) {
		return usageDenied(agySource)
	}
	st := status(agySource, "usage", domain.Error)
	st.Detail = "session_read"
	return st
}

type agyCursor struct {
	checkpoint
	Pending []int64 `json:"pending,omitempty"`
}

func (s *scanner) scanAgy(ctx context.Context, path string, from time.Time) (domain.AIPage, error) {
	var page domain.AIPage
	db, err := sqlite.Open(ctx, path, sqlite.OpenOptions{ReadOnly: true, BusyTimeout: time.Second})
	if err != nil {
		return page, err
	}
	defer db.Close()
	c := agyCursor{checkpoint: checkpoint{Salt: s.salt, UsageVersion: 3}}
	key := c.hash(agySource, filepath.Base(path))
	c.Session = c.hash("stream", key)
	cur := s.cursors[key]
	var saved agyCursor
	var start int64
	if json.Unmarshal([]byte(cur.Generation), &saved) == nil && saved.Salt == c.Salt && saved.UsageVersion == c.UsageVersion {
		start = cur.Position
	}
	// Revisit unfinished rows independently of the high-water mark. A newer
	// generation may have completed before its predecessor obtained a step.
	next := start
	pending := "[]"
	if start > 0 && len(saved.Pending) > 0 {
		raw, err := json.Marshal(saved.Pending)
		if err != nil {
			return page, err
		}
		pending = string(raw)
	}
	var pos int64
	for ctx.Err() == nil {
		rows, err := db.Query(ctx, `SELECT idx,data FROM gen_metadata WHERE idx>=?1 AND idx>=?2
 UNION ALL SELECT idx,data FROM gen_metadata WHERE idx>=?1 AND idx<?2 AND idx IN (SELECT value FROM json_each(?3))
 ORDER BY idx LIMIT 16`, pos, start, pending)
		if err != nil {
			return page, err
		}
		if len(rows.Values) == 0 {
			break
		}
		times := make(map[int64]time.Time)
		var ids []any
		for _, r := range rows.Values {
			data, _ := r[1].([]byte)
			if step, ok := agyStep(protoBytes(data, 1)); ok {
				if _, seen := times[step]; !seen {
					times[step] = time.Time{}
					ids = append(ids, step)
				}
			}
		}
		if len(ids) > 0 {
			steps, err := db.Query(ctx, "SELECT idx,substr(metadata,1,32) FROM steps WHERE idx IN ("+strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")+")", ids...)
			if err != nil {
				return page, err
			}
			for _, row := range steps.Values {
				b, _ := row[1].([]byte)
				ts := protoBytes(b, 1)
				if sec := protoInt(ts, 1); sec > 0 && sec < 1e12 {
					times[row[0].(int64)] = time.Unix(sec, protoInt(ts, 2))
				}
			}
		}
		for _, row := range rows.Values {
			idx, ok := row[0].(int64)
			if !ok || idx < pos || idx == 1<<63-1 {
				return page, errors.New("invalid generation index")
			}
			pos = idx + 1
			next = max(next, pos)
			data, _ := row[1].([]byte)
			gen := protoBytes(data, 1)
			step, linked := agyStep(gen)
			at := times[step]
			if !linked || at.IsZero() {
				c.Pending = append(c.Pending, idx)
				continue
			}
			if !at.Before(from) {
				if u := c.agyUsage(gen, idx, at); u != nil {
					page.Usage = append(page.Usage, *u)
				} else {
					c.Pending = append(c.Pending, idx)
				}
			}
		}
		if len(rows.Values) < 16 {
			break
		}
	}
	if next > 0 {
		gen, err := json.Marshal(c)
		if err != nil {
			return page, err
		}
		if next == start && string(gen) == cur.Generation {
			return page, ctx.Err()
		}
		page.Cursors = []domain.Cursor{{Source: agySource, StreamHash: key, Generation: string(gen), Position: next, UpdatedMS: time.Now().UnixMilli()}}
	}
	return page, ctx.Err()
}

// agy stores a protobuf per generation. Skip unknown fields without decoding
// prompt, tool or response payloads.
func protoField(b []byte, key protowire.Number, kind protowire.Type) (value, rest []byte) {
	for len(b) > 0 {
		n, t, k := protowire.ConsumeTag(b)
		if k < 0 {
			break
		}
		b = b[k:]
		size := protowire.ConsumeFieldValue(n, t, b)
		if size < 0 {
			break
		}
		if n == key && t == kind {
			return b[:size], b[size:]
		}
		b = b[size:]
	}
	return nil, nil
}

func protoInt(b []byte, n protowire.Number) int64 {
	raw, _ := protoField(b, n, protowire.VarintType)
	v, _ := protowire.ConsumeVarint(raw)
	return int64(v)
}

func protoBytes(b []byte, n protowire.Number) []byte {
	raw, _ := protoField(b, n, protowire.BytesType)
	v, _ := protowire.ConsumeBytes(raw)
	return v
}

func agyStep(gen []byte) (int64, bool) {
	for b := gen; len(b) > 0; {
		raw, rest := protoField(b, 20, protowire.BytesType)
		b = rest
		kv, _ := protowire.ConsumeBytes(raw)
		if string(protoBytes(kv, 1)) == "last_step_index" {
			step, err := strconv.ParseInt(string(protoBytes(kv, 2)), 10, 64)
			return step, err == nil && step >= 0
		}
	}
	return 0, false
}

func (c *checkpoint) agyUsage(gen []byte, idx int64, at time.Time) *domain.Usage {
	usage := protoBytes(gen, 4)
	fresh, cached := protoInt(usage, 2), protoInt(usage, 5)
	// Output already includes thinking tokens.
	t := tokens{Input: fresh + cached, Cached: cached, Output: protoInt(usage, 3)}
	if fresh < 0 || !t.valid() || t == (tokens{}) {
		return nil
	}
	id := c.hash(c.Session, strconv.FormatInt(idx, 10))
	if response := protoBytes(usage, 7); len(response) > 0 {
		id = c.hash("response", string(response))
	}
	u := c.usage("agy", "google", string(protoBytes(gen, 19)), id, at, t)
	u.Requests = new(int64(1))
	return &u
}
