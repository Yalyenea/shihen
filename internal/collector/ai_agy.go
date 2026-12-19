package collector

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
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
		seen := map[string]time.Time{}
		h := health{}
		return s.pollUsage(ctx, 10*time.Second, emit, func() error {
			st := status(agySource, "usage", domain.Unsupported)
			st.Detail = "no_sessions"
			entries, err := os.ReadDir(dir)
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				return h.report(emit, agyError(err))
			}
			from := startDay(time.Now()).AddDate(0, 0, -89)
			for _, entry := range entries {
				if ctx.Err() != nil {
					return nil
				}
				if !entry.Type().IsRegular() || filepath.Ext(entry.Name()) != ".db" {
					continue
				}
				path := filepath.Join(dir, entry.Name())
				info, err := entry.Info()
				if err != nil {
					continue
				}
				mod := info.ModTime()
				if wal, err := os.Lstat(path + "-wal"); err == nil && wal.ModTime().After(mod) {
					mod = wal.ModTime()
				}
				if mod.Before(from) {
					continue
				}
				if st.State == domain.Unsupported {
					st = status(agySource, "usage", domain.Active)
				}
				if seen[path] == mod {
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
				seen[path] = mod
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

func (s *scanner) scanAgy(ctx context.Context, path string, from time.Time) (domain.AIPage, error) {
	var page domain.AIPage
	db, err := sqlite.Open(ctx, path, sqlite.OpenOptions{ReadOnly: true, BusyTimeout: time.Second})
	if err != nil {
		return page, err
	}
	defer db.Close()
	c := checkpoint{Salt: s.salt, UsageVersion: 1}
	key := c.hash(agySource, filepath.Base(path))
	c.Session = c.hash("stream", key)
	cur := s.cursors[key]
	var saved checkpoint
	var start int64
	if json.Unmarshal([]byte(cur.Generation), &saved) == nil && saved.UsageVersion == c.UsageVersion {
		start = cur.Position
	}
	pos := start
	next := start
	// Every generation links to a trajectory step. Only the timestamp prefix
	// of step metadata is needed, never step_payload or the transcript.
	times := make(map[int64]time.Time)
	for ctx.Err() == nil {
		rows, err := db.Query(ctx, "SELECT idx,data FROM gen_metadata WHERE idx>=? ORDER BY idx LIMIT 16", pos)
		if err != nil {
			return page, err
		}
		if len(rows.Values) == 0 {
			break
		}
		if pos == start {
			steps, err := db.Query(ctx, "SELECT idx,substr(metadata,1,32) FROM steps")
			if err != nil {
				return page, err
			}
			for _, row := range steps.Values {
				b, _ := row[1].([]byte)
				ts := protoBytes(b, 1)
				sec := protoInt(ts, 1)
				if sec > 0 && sec < 1e12 {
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
			data, _ := row[1].([]byte)
			if u := c.agyUsage(data, idx, times, from); u != nil {
				page.Usage = append(page.Usage, *u)
				next = pos
			}
		}
		if len(rows.Values) < 16 {
			break
		}
	}
	// An in-progress generation may not have usage or a linked step yet.
	// Leave the unfinished tail available for the next database change.
	if next != start {
		gen, err := json.Marshal(c)
		if err != nil {
			return page, err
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

func (c *checkpoint) agyUsage(data []byte, idx int64, times map[int64]time.Time, from time.Time) *domain.Usage {
	gen := protoBytes(data, 1)
	usage := protoBytes(gen, 4)
	fresh, cached := protoInt(usage, 2), protoInt(usage, 5)
	// Output already includes thinking tokens.
	t := tokens{Input: fresh + cached, Cached: cached, Output: protoInt(usage, 3)}
	if fresh < 0 || !t.valid() || t == (tokens{}) {
		return nil
	}
	var at time.Time
	for b := gen; len(b) > 0; {
		raw, rest := protoField(b, 20, protowire.BytesType)
		b = rest
		kv, _ := protowire.ConsumeBytes(raw)
		if string(protoBytes(kv, 1)) == "last_step_index" {
			step, err := strconv.ParseInt(string(protoBytes(kv, 2)), 10, 64)
			if err != nil {
				return nil
			}
			at = times[step]
			break
		}
	}
	if at.IsZero() || at.Before(from) {
		return nil
	}
	id := c.hash(c.Session, strconv.FormatInt(idx, 10))
	if response := protoBytes(usage, 7); len(response) > 0 {
		id = c.hash("response", string(response))
	}
	u := c.usage("agy", "google", string(protoBytes(gen, 19)), id, at, t)
	u.Requests = new(int64(1))
	estimate(&u, 0, 0)
	return &u
}
