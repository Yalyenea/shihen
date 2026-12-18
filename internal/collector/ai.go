package collector

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"shihen/internal/domain"
)

type scanner struct {
	agent, source, home, salt string
	cursors                   map[string]domain.Cursor
	files                     []string
	hot                       map[string]bool
	discovered                time.Time
	discoveryErr              error
}

func newAI(agent string) source {
	id := "ai:" + agent
	return source{id, func(ctx context.Context, resume []domain.Cursor, emit func(domain.Event) error) error {
		home, err := os.UserHomeDir()
		if err != nil {
			return waitStatus(ctx, emit, status(id, "usage", domain.Unsupported))
		}
		s := newScanner(agent, home, resume)
		h := health{}
		return poll(ctx, 5*time.Second, func() error {
			now := time.Now()
			from := startDay(now).AddDate(0, 0, -89)
			st := status(id, "usage", domain.Active)
			full := now.Sub(s.discovered) >= time.Minute
			if full {
				s.files = s.discover(from)
				clear(s.hot)
				s.discovered = now
			}
			if len(s.files) == 0 {
				st.State = domain.Unsupported
				st.Detail = "no_sessions"
			}
			if errors.Is(s.discoveryErr, os.ErrPermission) {
				st = usageDenied(id)
			} else if s.discoveryErr != nil {
				st.State = domain.Error
				st.Detail = "session_discovery"
			}
			for _, name := range s.files {
				if ctx.Err() != nil {
					return nil
				}
				if !full && !s.hot[name] {
					continue
				}
				var sendErr error
				err := s.scan(ctx, name, from, func(e domain.Event) error { sendErr = emit(e); return sendErr })
				if sendErr != nil {
					return sendErr
				}
				if errors.Is(err, os.ErrPermission) {
					st = usageDenied(id)
				} else if err != nil && !errors.Is(err, os.ErrNotExist) && st.State == domain.Active {
					st.State = domain.Error
					st.Detail = "session_read"
				}
			}
			return h.report(emit, st)
		})
	}}
}

func startDay(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, t.Location())
}

func newScanner(agent, home string, resume []domain.Cursor) *scanner {
	s := &scanner{agent: agent, source: "ai:" + agent, home: filepath.Join(home, "."+agent), hot: make(map[string]bool), cursors: make(map[string]domain.Cursor)}
	// The salt lives only in this source's local cursors, never in UI events.
	for _, cur := range resume {
		if cur.Source != s.source {
			continue
		}
		var c checkpoint
		if json.Unmarshal([]byte(cur.Generation), &c) != nil || len(c.Salt) != 32 {
			continue
		}
		if s.salt == "" {
			s.salt = c.Salt
		}
		if s.salt == c.Salt {
			s.cursors[cur.StreamHash] = cur
		}
	}
	if s.salt == "" {
		var salt [16]byte
		rand.Read(salt[:])
		s.salt = hex.EncodeToString(salt[:])
	}
	return s
}

func usageDenied(id string) domain.Status {
	st := status(id, "usage", domain.NeedsPermission)
	st.Permission = domain.SessionFolder

	return st
}

func (s *scanner) discover(from time.Time) []string {
	s.discoveryErr = nil
	// Inspect only real directories along the allowlisted relative path.
	entries := func(relative string) []os.DirEntry {
		path := s.home
		for _, part := range strings.Split("./"+filepath.ToSlash(relative), "/") {
			path = filepath.Join(path, part)
			info, err := os.Lstat(path)
			if err != nil {
				if !errors.Is(err, os.ErrNotExist) {
					s.discoveryErr = err
				}
				return nil
			}
			if !info.IsDir() {
				return nil
			}
		}
		result, err := os.ReadDir(path)
		if err != nil {
			s.discoveryErr = err
		}
		return result
	}
	var files []string
	add := func(relative, prefix string) {
		for _, entry := range entries(relative) {
			if entry.Type().IsRegular() && strings.HasPrefix(entry.Name(), prefix) && strings.HasSuffix(entry.Name(), ".jsonl") {
				files = append(files, filepath.Join(s.home, relative, entry.Name()))
			}
		}
	}
	if s.agent == "claude" || s.agent == "qoder" {
		for _, proj := range entries("projects") {
			if !proj.Type().IsDir() {
				continue
			}
			projRel := filepath.Join("projects", proj.Name())
			for _, entry := range entries(projRel) {
				if entry.Type().IsRegular() && strings.HasSuffix(entry.Name(), ".jsonl") {
					files = append(files, filepath.Join(s.home, projRel, entry.Name()))
				} else if entry.Type().IsDir() {
					add(filepath.Join(projRel, entry.Name(), "subagents"), "")
				}
			}
		}
	} else {
		for i := 89; i >= 0; i-- {
			add("sessions/"+from.AddDate(0, 0, i).Format("2006/01/02"), "rollout-")
		}
		add("archived_sessions", "rollout-")
	}
	return files
}

func (s *scanner) scan(ctx context.Context, path string, from time.Time, emit func(domain.Event) error) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.ModTime().Before(from) {
		return nil
	}
	s.hot[path] = time.Since(info.ModTime()) < 10*time.Minute
	rel, err := filepath.Rel(s.home, path)
	if err != nil {
		return err
	}
	stat := info.Sys().(*syscall.Stat_t)
	file := fmt.Sprintf("%d:%d", stat.Dev, stat.Ino)
	c := checkpoint{Salt: s.salt, File: file}
	key := c.hash(s.source, filepath.Base(path))
	if s.agent == "claude" || s.agent == "qoder" {
		parts := strings.Split(filepath.ToSlash(rel), "/")
		if len(parts) >= 3 && parts[0] == "projects" {
			key = c.hash(append([]string{s.source}, parts[1:]...)...)
		} else {
			key = c.hash(s.source, filepath.Base(filepath.Dir(path)), filepath.Base(path))
		}
	}
	c.Session = c.hash("stream", key)
	pos := int64(0)
	if cur, ok := s.cursors[key]; ok && cur.Position >= 0 && cur.Position <= info.Size() {
		var saved checkpoint
		if json.Unmarshal([]byte(cur.Generation), &saved) == nil && saved.File == file && saved.Salt == s.salt {
			c = saved
			pos = cur.Position
		}
	}
	if pos == info.Size() {
		return nil
	}
	root, err := os.OpenRoot(s.home)
	if err != nil {
		return err
	}
	defer root.Close()
	f, err := root.OpenFile(rel, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	actual, err := f.Stat()
	if err != nil {
		return err
	}
	if !os.SameFile(info, actual) {
		return nil
	}
	r := bufio.NewReaderSize(io.NewSectionReader(f, pos, info.Size()-pos), 64<<10)
	start := pos
	var page domain.AIPage
	flush := func() error {
		if start == pos {
			return nil
		}
		data, err := json.Marshal(c)
		if err != nil {
			return err
		}
		cur := domain.Cursor{Source: s.source, StreamHash: key, Position: pos, Generation: string(data), UpdatedMS: time.Now().UnixMilli()}
		page.Cursors = []domain.Cursor{cur}
		snapshot := page
		if err := emit(domain.Event{AI: &snapshot}); err != nil {
			return err
		}
		s.cursors[key] = cur
		page = domain.AIPage{}
		start = pos
		return nil
	}
	for ctx.Err() == nil {
		line, n, err := completeLine(r)
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		var u *domain.Usage
		if s.agent == "codex" {
			var qs []domain.Quota
			u, qs = c.codex(line, from, pos)
			for _, q := range qs {
				i := slices.IndexFunc(page.Quotas, func(v domain.Quota) bool { return v.Scope == q.Scope })
				if i < 0 {
					page.Quotas = append(page.Quotas, q)
				} else if page.Quotas[i].AtMS <= q.AtMS {
					page.Quotas[i] = q
				}
			}
		} else {
			u = c.assistant(s.agent, line, from)
		}
		if u != nil {
			i := slices.IndexFunc(page.Usage, func(v domain.Usage) bool { return v.EventID == u.EventID })
			if i < 0 {
				page.Usage = append(page.Usage, *u)
			} else {
				page.Usage[i] = *u
			}
		}
		pos += n
		if len(page.Usage) >= 256 || len(page.Quotas) >= 256 || pos-start >= 4<<20 {
			if err := flush(); err != nil {
				return err
			}
		}
	}
	return flush()
}

// Never advance over a partial tail. Discard oversized lines in bounded chunks.
func completeLine(r *bufio.Reader) ([]byte, int64, error) {
	var line []byte
	var n int64
	for {
		part, err := r.ReadSlice('\n')
		n += int64(len(part))
		if n <= 8<<20 {
			if line == nil && err == nil {
				return part, n, nil
			}
			line = append(line, part...)
		} else {
			line = nil
		}
		if err != bufio.ErrBufferFull {
			return line, n, err
		}
	}
}
