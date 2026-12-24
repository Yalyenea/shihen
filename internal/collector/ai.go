package collector

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"shihen/internal/domain"
)

type scanner struct {
	agent, source, home, salt string
	piSessions                string
	cursors                   map[string]domain.Cursor
	files                     []string
	hot                       map[string]bool
	scanned                   map[string]os.FileInfo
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
		switch agent {
		case "pi":
			if dir := os.Getenv("PI_CODING_AGENT_DIR"); dir != "" {
				s.home = piAgentDir(home, dir)
				s.piSessions = "sessions"
			}
		case "omp":
			s.ompRoot(home)
		case "kimi":
			if dir := os.Getenv("KIMI_CODE_HOME"); dir != "" {
				s.home = dir
			}
		case "qwen":
			if dir := os.Getenv("QWEN_HOME"); dir != "" {
				s.home = dir
			}
		}
		h := health{}
		return s.pollUsage(ctx, 5*time.Second, emit, func() error {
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
			if full {
				for path := range s.scanned {
					if _, present := s.hot[path]; !present {
						delete(s.scanned, path)
					}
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
	s := &scanner{agent: agent, source: "ai:" + agent, home: filepath.Join(home, "."+agent), hot: make(map[string]bool), scanned: make(map[string]os.FileInfo), cursors: make(map[string]domain.Cursor)}
	switch agent {
	case "pi", "omp":
		s.piSessions = "agent/sessions"
	case "kimi":
		s.home = filepath.Join(home, ".kimi-code")
	}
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
	switch s.agent {
	case "kimi":
		return kimiFiles(s.home, entries)
	case "omp":
		return ompFiles(s.home, s.piSessions, entries)
	case "qwen":
		for _, project := range entries("projects") {
			if project.IsDir() {
				add(filepath.Join("projects", project.Name(), "chats"), "")
			}
		}
	case "pi":
		for _, dir := range entries(s.piSessions) {
			if dir.IsDir() {
				add(filepath.Join(s.piSessions, dir.Name()), "")
			}
		}
	case "claude", "qoder", "qoder-cn":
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
	case "codex":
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
	if sameStamp(s.scanned[path], info) {
		return nil
	}
	rel, err := filepath.Rel(s.home, path)
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(s.home)
	if err != nil {
		return err
	}
	defer root.Close()
	f, err := root.OpenFile(rel, transcriptFlags, 0)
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
	file, err := transcriptID(f, actual)
	if err != nil {
		return err
	}
	c := checkpoint{Salt: s.salt, File: file}
	key := c.hash(s.source, filepath.Base(path))
	if s.agent == "kimi" || s.agent == "omp" || s.agent == "qwen" {
		key = c.hash(s.source, rel)
	}
	if s.agent == "claude" || s.agent == "qoder" || s.agent == "qoder-cn" {
		parts := strings.Split(filepath.ToSlash(rel), "/")
		if len(parts) >= 3 && parts[0] == "projects" {
			key = c.hash(append([]string{s.source}, parts[1:]...)...)
		} else {
			key = c.hash(s.source, filepath.Base(filepath.Dir(path)), filepath.Base(path))
		}
	}
	c.Session = c.hash("stream", key)
	c.UsageVersion = 1
	if s.agent == "kimi" {
		// Multiple agents in one Kimi Code session have separate wire files.
		c.Session = c.hash("session", filepath.Dir(filepath.Dir(filepath.Dir(rel))))
	}
	if s.agent == "pi" {
		// Replay old assistant IDs in place, adding Pi costs and operations.
		c.UsageVersion = 2
	}
	pos := int64(0)
	if cur, ok := s.cursors[key]; ok && cur.Position >= 0 {
		var saved checkpoint
		if json.Unmarshal([]byte(cur.Generation), &saved) == nil && saved.Salt == s.salt {
			if saved.UsageVersion < c.UsageVersion {
				// Retain the salt so legacy rows can be identified during backfill.
				c.ReplayUntil = cur.Position
			} else if saved.File == file && cur.Position <= info.Size() {
				c = saved
				pos = cur.Position
			}
		}
	}
	if pos == info.Size() {
		s.scanned[path] = info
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
		switch s.agent {
		case "codex":
			u = c.codex(line, from, pos, &page)
		case "kimi":
			u = c.kimi(line, from, key, pos)
		case "qwen":
			u = c.qwen(line, from, pos)
		case "pi", "omp":
			u = c.pi(s.agent, line, from)
		default:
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
	if err := flush(); err != nil {
		return err
	}
	if ctx.Err() == nil {
		s.scanned[path] = info
	}
	return nil
}

func sameStamp(a, b os.FileInfo) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return a.Size() == b.Size() && a.ModTime() == b.ModTime() && os.SameFile(a, b)
}

type dbStamp struct {
	db, wal os.FileInfo
	from    int64
}

func (d dbStamp) matches(other dbStamp) bool {
	return d.from == other.from && sameStamp(d.db, other.db) && sameStamp(d.wal, other.wal)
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
