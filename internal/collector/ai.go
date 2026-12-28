package collector

import (
	"bufio"
	"cmp"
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
	"time"

	"shihen/internal/domain"

	"github.com/klauspost/compress/zstd"
)

// Retention and explicit history clears are enforced on write. A rolling
// discovery cutoff would permanently skip events behind a saved cursor.
var usageStart = time.UnixMilli(1)

type scanner struct {
	refresh                   usageRefresh
	quotaRequests             <-chan struct{}
	agent, source, home, salt string
	piSessions                string
	cursors                   map[string]domain.Cursor
	files                     []string
	hot                       map[string]bool
	scanned                   map[string]os.FileInfo
	claudeStats               os.FileInfo
	claudeRefresh             time.Time
	claudeHasDaily            bool
	discovered                time.Time
	discoveryErr              error
}

func expandAgentDir(home, dir string) string {
	if dir == "~" {
		return home
	}
	if rest, ok := strings.CutPrefix(filepath.ToSlash(dir), "~/"); ok {
		return filepath.Join(home, rest)
	}
	return filepath.Clean(dir)
}

func configuredScanner(agent, home string, resume []domain.Cursor) *scanner {
	s := newScanner(agent, home, resume)
	switch agent {
	case "codex":
		if dir := os.Getenv("CODEX_HOME"); filepath.IsAbs(dir) {
			s.home = dir
		}
	case "claude":
		if dir := os.Getenv("CLAUDE_CONFIG_DIR"); filepath.IsAbs(dir) {
			s.home = dir
		}
	case "pi":
		if dir := os.Getenv("PI_CODING_AGENT_DIR"); dir != "" {
			s.home = expandAgentDir(home, dir)
			s.piSessions = "sessions"
		}
	case "omp":
		s.ompRoot(home)
	case "kimi":
		if dir := expandAgentDir(home, os.Getenv("KIMI_CODE_HOME")); filepath.IsAbs(dir) {
			s.home = dir
		}
	case "qwen":
		if dir := expandAgentDir(home, os.Getenv("QWEN_HOME")); filepath.IsAbs(dir) {
			s.home = dir
		}
	}
	return s
}

type usageRefresh chan time.Duration

// The engine is the sole sender. Only the latest selection matters during a scan.
func (changes usageRefresh) SetUsageRefresh(d time.Duration) {
	select {
	case <-changes:
	default:
	}
	changes <- d
}

func (changes usageRefresh) ticker(interval time.Duration) *time.Ticker {
	select {
	case d := <-changes:
		interval = cmp.Or(d, interval)
	default:
	}
	return time.NewTicker(interval)
}

func (changes usageRefresh) poll(ctx context.Context, interval time.Duration, scan func() error) error {
	tick := changes.ticker(interval)
	defer tick.Stop()
	if err := scan(); err != nil {
		return err
	}
	for ctx.Err() == nil {
		select {
		case <-ctx.Done():
			return nil
		case d := <-changes:
			tick.Reset(cmp.Or(d, interval))
		case <-tick.C:
			if err := scan(); err != nil {
				return err
			}
		}
	}
	return nil
}

type usageSource struct {
	usageRefresh
	source
}

func (changes usageRefresh) source(id string, run func(context.Context, []domain.Cursor, func(domain.Event) error) error) usageSource {
	return usageSource{changes, source{id, run}}
}

type aiSource struct {
	usageRefresh
	agent    string
	requests <-chan struct{}
}

func newAI(agent string) domain.Collector {
	a := aiSource{agent: agent, usageRefresh: make(usageRefresh, 1)}
	if quotaCLI[agent] == "" {
		return a.usageRefresh.source(a.ID(), a.Run)
	}
	return a
}

func (a aiSource) ID() string { return "ai:" + a.agent }

func (a aiSource) WithQuotaRequests(ch <-chan struct{}) domain.Collector {
	a.requests = ch
	return a
}

func (a aiSource) Run(ctx context.Context, resume []domain.Cursor, emit func(domain.Event) error) error {
	if ctx.Err() != nil {
		return nil
	}
	agent, id := a.agent, a.ID()
	home, err := os.UserHomeDir()
	if err != nil {
		return waitStatus(ctx, emit, status(id, "usage", domain.Unsupported))
	}
	s := configuredScanner(agent, home, resume)
	s.quotaRequests = a.requests
	s.refresh = a.usageRefresh
	if agent == "agy" {
		return s.runAgy(ctx, home, emit)
	}
	h := health{}
	return s.pollUsage(ctx, home, 5*time.Second, emit, func() error {
		now := time.Now()
		st := status(id, "usage", domain.Active)
		full := now.Sub(s.discovered) >= time.Minute
		if full {
			s.files = s.discover()
			clear(s.hot)
			s.discovered = now
		}
		hasDaily := false
		if agent == "claude" {
			var sendErr error
			var err error
			hasDaily, err = s.claudeDaily(func(e domain.Event) error { sendErr = emit(e); return sendErr })
			if sendErr != nil {
				return sendErr
			}
			if errors.Is(err, os.ErrPermission) {
				st = usageDenied(id)
			} else if err != nil {
				st.State = domain.Error
				st.Detail = "session_read"
			}
		}
		if len(s.files) == 0 && !hasDaily && st.State == domain.Active {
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
			err := s.scan(ctx, name, usageStart, func(e domain.Event) error { sendErr = emit(e); return sendErr })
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
		var c struct{ Salt string }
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

func (s *scanner) discover() []string {
	s.discoveryErr = nil
	// Inspect only real directories along the allowlisted relative path.
	// Cache verified prefixes within this pass to avoid repeating Lstat on parent dirs.
	verified := make(map[string]bool)
	entries := func(relative string) []os.DirEntry {
		path := s.home
		for _, part := range strings.Split("./"+filepath.ToSlash(relative), "/") {
			path = filepath.Join(path, part)
			if verified[path] {
				continue
			}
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
			verified[path] = true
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
			if entry.Type().IsRegular() && strings.HasPrefix(entry.Name(), prefix) && s.transcript(entry.Name()) {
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
				if entry.Type().IsRegular() && s.transcript(entry.Name()) {
					files = append(files, filepath.Join(s.home, projRel, entry.Name()))
				} else if entry.Type().IsDir() {
					add(filepath.Join(projRel, entry.Name(), "subagents"), "")
				}
			}
		}
	case "codex":
		// Visit newest first, including old sessions that are still active.
		var visit func(string, int)
		visit = func(dir string, depth int) {
			if depth == 3 {
				add(dir, "rollout-")
				return
			}
			dirs := entries(dir)
			for _, d := range slices.Backward(dirs) {
				if !d.IsDir() || len(d.Name()) != []int{4, 2, 2}[depth] || strings.Trim(d.Name(), "0123456789") != "" {
					continue
				}
				visit(filepath.Join(dir, d.Name()), depth+1)
			}
		}
		visit("sessions", 0)
		add("archived_sessions", "rollout-")
	}
	return files
}

func (s *scanner) transcript(name string) bool {
	return strings.HasSuffix(name, ".jsonl") ||
		(s.agent == "codex" || s.agent == "claude") && strings.HasSuffix(name, ".jsonl.zst")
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
	compressed := strings.HasSuffix(rel, ".zst")
	if compressed {
		// Compression changes the file identity, not the session or event IDs.
		file = fmt.Sprintf("zstd:%s:%d:%d", file, info.Size(), info.ModTime().UnixNano())
		rel = strings.TrimSuffix(rel, ".zst")
	}
	c := checkpoint{Salt: s.salt, File: file}
	key := c.hash(s.source, filepath.Base(rel))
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
	c.UsageVersion = 2
	if s.agent == "kimi" {
		// Multiple agents in one Kimi Code session have separate wire files.
		c.Session = c.hash("session", filepath.Dir(filepath.Dir(filepath.Dir(rel))))
	}
	if s.agent == "pi" {
		c.UsageVersion = 3
	}
	pos := int64(0)
	if cur, ok := s.cursors[key]; ok && cur.Position >= 0 {
		var saved checkpoint
		if json.Unmarshal([]byte(cur.Generation), &saved) == nil && saved.Salt == s.salt {
			if saved.UsageVersion < c.UsageVersion {
				// Retain the salt so legacy rows can be identified during backfill.
				if saved.UsageVersion == 0 {
					c.ReplayUntil = cur.Position
				} else if saved.ReplayUntil > cur.Position {
					c.ReplayUntil = saved.ReplayUntil
				}
			} else if saved.File == file && (compressed || cur.Position <= info.Size()) {
				c = saved
				pos = cur.Position
			}
		}
	}
	if compressed && c.ZstdComplete || !compressed && pos == info.Size() {
		s.scanned[path] = info
		return nil
	}
	var input io.Reader
	if compressed {
		dec, err := zstd.NewReader(io.LimitReader(f, info.Size()), zstd.WithDecoderConcurrency(1), zstd.WithDecoderMaxMemory(128<<20))
		if err != nil {
			return err
		}
		defer dec.Close()
		// Cap total decompressed output to guard against corrupt or crafted archives.
		limited := io.LimitReader(dec, 1<<30)
		// Cursor positions and legacy counter IDs use uncompressed byte offsets.
		for rem := pos; rem > 0; {
			if err := ctx.Err(); err != nil {
				return err
			}
			step := min(rem, int64(256<<10))
			n, err := io.CopyN(io.Discard, limited, step)
			rem -= n
			if err != nil {
				return err
			}
		}
		input = limited
	} else {
		input = io.NewSectionReader(f, pos, info.Size()-pos)
	}
	r := bufio.NewReaderSize(input, 64<<10)
	start := pos
	var page domain.AIPage
	flush := func() error {
		if start == pos && !c.ZstdComplete {
			return nil
		}
		saved := c
		if c.ZstdComplete {
			saved = checkpoint{Salt: c.Salt, File: c.File, UsageVersion: c.UsageVersion, ZstdComplete: true}
		}
		data, err := json.Marshal(saved)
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
		line, n, err := transcriptLine(r, s.agent == "codex")
		if err == io.EOF {
			if !compressed || n == 0 {
				c.ZstdComplete = compressed
				break
			}
			// Only a closed archive can end with a record without a newline.
			err = nil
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

func completeLine(r *bufio.Reader) ([]byte, int64, error) {
	return transcriptLine(r, false)
}

// Never advance over a partial tail. Discard oversized lines in bounded chunks.
func transcriptLine(r *bufio.Reader, codex bool) ([]byte, int64, error) {
	var line []byte
	var n int64
	var skip bool
	for {
		part, err := r.ReadSlice('\n')
		if n == 0 && err == bufio.ErrBufferFull && codex {
			skip = unmeteredCodexLine(part)
		}
		n += int64(len(part))
		if !skip && n <= 8<<20 {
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
