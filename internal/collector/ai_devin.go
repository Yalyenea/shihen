package collector

import (
	"bufio"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/plugins/sqlite"
	"shihen/internal/domain"
)

const devinSource = "ai:devin"

type devinSession struct {
	Salt  string
	First string // hash of first CLI request owning the Desktop aggregate's slot
}

type devinReader struct {
	checkpoint
	first map[string]string
	seen  map[string]dbStamp
}

func newDevinReader(resume []domain.Cursor) *devinReader {
	s := newScanner("devin", "", resume)
	r := &devinReader{checkpoint: checkpoint{Salt: s.salt}, first: make(map[string]string), seen: make(map[string]dbStamp)}
	for key, cur := range s.cursors {
		var session devinSession
		if json.Unmarshal([]byte(cur.Generation), &session) == nil {
			r.first[key] = session.First
		}
	}
	return r
}

func newDevin() usageSource {
	refresh := make(usageRefresh, 1)
	return refresh.source(devinSource, func(ctx context.Context, resume []domain.Cursor, emit func(domain.Event) error) error {
		home, err := os.UserHomeDir()
		if err != nil {
			return waitStatus(ctx, emit, status(devinSource, "usage", domain.Unsupported))
		}
		config, err := os.UserConfigDir()
		if err != nil {
			return waitStatus(ctx, emit, status(devinSource, "usage", domain.Unsupported))
		}
		data := os.Getenv("XDG_DATA_HOME")
		if runtime.GOOS == "windows" {
			data = config
		} else if !filepath.IsAbs(data) {
			data = filepath.Join(home, ".local", "share")
		}
		cli := filepath.Join(data, "devin", "cli")
		reader := newDevinReader(resume)
		h := health{}
		return refresh.poll(ctx, 10*time.Second, func() error {
			st, err := reader.scan(ctx, cli, config, usageStart, emit)
			if err != nil {
				return err
			}
			return h.report(emit, st)
		})
	})
}

// CLI logs can revise earlier nodes, and Desktop usage is cumulative. Rebuild
// changed files only, including writes confined to SQLite's WAL.
func (r *devinReader) scan(ctx context.Context, cli, config string, from time.Time, emit func(domain.Event) error) (domain.Status, error) {
	st := status(devinSource, "usage", domain.Unsupported)
	st.Detail = "no_sessions"
	fail := func(err error) {
		if errors.Is(err, os.ErrNotExist) {
			return
		}
		if errors.Is(err, os.ErrPermission) {
			st = usageDenied(devinSource)
			return
		}
		st = status(devinSource, "usage", domain.Error)
		st.Detail = "session_read"
	}
	var sendErr error
	read := func(path string, desktop bool) {
		if ctx.Err() != nil || sendErr != nil {
			return
		}
		info, err := os.Lstat(path)
		if err != nil {
			fail(err)
			return
		}
		if !info.Mode().IsRegular() {
			return
		}
		side := path + "-wal"
		if !desktop && filepath.Ext(path) == ".jsonl" {
			side = filepath.Join(filepath.Dir(path), "meta.json")
		}
		aux, err := os.Lstat(side)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			fail(err)
			return
		}
		if aux != nil && !aux.Mode().IsRegular() {
			return
		}
		if info.ModTime().Before(from) && (aux == nil || aux.ModTime().Before(from)) {
			return
		}
		if st.State == domain.Unsupported {
			st = status(devinSource, "usage", domain.Active)
		}
		stamp := dbStamp{info, aux, from.UnixMilli()}
		if r.seen[path].matches(stamp) {
			return
		}
		var usage []domain.Usage
		if desktop {
			usage, err = r.desktop(ctx, path, info, aux, from)
		} else if filepath.Ext(path) == ".db" {
			usage, err = r.cliDB(ctx, path, from)
		} else {
			usage, err = r.cliLog(ctx, path, info, aux, from)
		}
		if err != nil {
			fail(err)
			return
		}
		if sendErr = r.publish(usage, desktop, emit); sendErr == nil {
			r.seen[path] = stamp
		}
	}
	list := func(path string) []os.DirEntry {
		fi, err := os.Lstat(path)
		if err != nil {
			fail(err)
			return nil
		}
		if !fi.IsDir() {
			return nil
		}
		entries, err := os.ReadDir(path)
		if err != nil {
			fail(err)
		}
		return entries
	}
	read(filepath.Join(cli, "sessions.db"), false)
	root := filepath.Join(cli, "sessions")
	for _, entry := range list(root) {
		if entry.IsDir() {
			read(filepath.Join(root, entry.Name(), "log.jsonl"), false)
		}
	}
	// Both spellings can resolve to the same directory on macOS and Windows.
	var prior os.FileInfo
	for _, name := range []string{"Devin", "devin"} {
		dirInfo, err := os.Lstat(filepath.Join(config, name))
		if err != nil {
			fail(err)
			continue
		}
		if !dirInfo.IsDir() || prior != nil && os.SameFile(prior, dirInfo) {
			continue
		}
		prior = dirInfo
		for _, dir := range []string{"acp-events", "acp-messages"} {
			root := filepath.Join(config, name, "User", dir)
			for _, entry := range list(root) {
				ext := filepath.Ext(entry.Name())
				if (dir == "acp-events" && ext == ".ndjson") || (dir == "acp-messages" && ext == ".db") {
					read(filepath.Join(root, entry.Name()), true)
				}
			}
		}
	}
	return st, sendErr
}

func (r *devinReader) publish(rows []domain.Usage, desktop bool, emit func(domain.Event) error) error {
	var page domain.AIPage
	updated := make(map[string]bool)
	for _, u := range rows {
		session := *u.SessionHash
		first := r.first[session]
		if desktop && first != "" {
			continue
		}
		// Reserve one stable event ID per session. A later authoritative CLI
		// import replaces a prior Desktop rollup without counting both.
		if !updated[session] {
			updated[session] = true
			if !desktop && first == "" {
				first = u.EventID
			}
			r.first[session] = first
			gen, err := json.Marshal(devinSession{r.Salt, first})
			if err != nil {
				return err
			}
			page.Cursors = append(page.Cursors, domain.Cursor{Source: devinSource, StreamHash: session, Generation: string(gen), UpdatedMS: time.Now().UnixMilli()})
		}
		if desktop || u.EventID == first {
			u.EventID = session
		}
		page.Usage = append(page.Usage, u)
		if len(page.Usage) >= 256 {
			snapshot := page
			if err := emit(domain.Event{AI: &snapshot}); err != nil {
				return err
			}
			page = domain.AIPage{}
		}
	}
	if len(page.Usage) != 0 {
		return emit(domain.Event{AI: &page})
	}
	return nil
}

type devinMetrics struct {
	Input  int64 `json:"input_tokens"`
	Output int64 `json:"output_tokens"`
	Read   int64 `json:"cache_read_tokens"`
	Write  int64 `json:"cache_creation_tokens"`
}
type devinMetadata struct {
	devinMetrics
	Metrics *devinMetrics
	Model   string          `json:"generation_model"`
	Request string          `json:"request_id"`
	Created json.RawMessage `json:"created_at"`
}

func devinTime(value json.RawMessage) time.Time {
	s := strings.Trim(string(value), "\"")
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t
	}
	n, err := strconv.ParseFloat(s, 64)
	if err != nil || !(n > 0 && n < 1e14) {
		return time.Time{}
	}
	if n < 1e12 {
		n *= 1000
	}
	return time.UnixMilli(int64(n))
}

func devinModel(values ...string) string {
	for _, v := range values {
		v = strings.TrimSpace(v)
		m := strings.ToLower(v)
		if m != "" && m != "adaptive" && m != "fusion" && !strings.HasPrefix(m, "fusion-") {
			return modelName(v)
		}
	}
	return "unknown"
}

func (r *devinReader) record(session, model, id string, at time.Time, m devinMetrics, from time.Time) *domain.Usage {
	if at.Before(from) || session == "" || m.Input < 0 || m.Read < 0 || m.Write < 0 || m.Output < 0 || m.Input > 1e12 || m.Read > 1e12 || m.Write > 1e12 {
		return nil
	}
	t := tokens{Input: m.Input + m.Read + m.Write, Cached: m.Read, Output: m.Output}
	if !t.valid() || t == (tokens{}) {
		return nil
	}
	c := checkpoint{Salt: r.Salt, Session: r.hash("session", session)}
	u := c.usage("devin", "devin", model, c.hash(c.Session, id), at, t)
	if m.Write > 0 {
		u.CacheWriteTokens = new(m.Write)
	}
	if id != "" {
		u.Requests = new(int64(1))
	}
	return &u
}

func (r *devinReader) cliRecord(session, model string, node int64, meta devinMetadata, at, from time.Time) *domain.Usage {
	if meta.Metrics == nil {
		return nil
	}
	if created := devinTime(meta.Created); !created.IsZero() {
		at = created
	}
	id := fmt.Sprintf("node:%d", node)
	if meta.Request != "" {
		id = "request:" + meta.Request
	}
	return r.record(session, devinModel(meta.Model, model), id, at, *meta.Metrics, from)
}

func devinFile(path string, info os.FileInfo) (*os.File, error) {
	f, err := os.OpenFile(path, transcriptFlags, 0)
	if err != nil {
		return nil, err
	}
	actual, err := f.Stat()
	if err != nil || !os.SameFile(info, actual) {
		f.Close()
		return nil, os.ErrInvalid
	}
	return f, nil
}

func devinLines(ctx context.Context, path string, info os.FileInfo, visit func([]byte)) error {
	f, err := devinFile(path, info)
	if err != nil {
		return err
	}
	defer f.Close()
	reader := bufio.NewReaderSize(io.LimitReader(f, info.Size()), 64<<10)
	for ctx.Err() == nil {
		line, _, err := completeLine(reader)
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		visit(line)
	}
	return ctx.Err()
}

func (r *devinReader) cliLog(ctx context.Context, path string, info, aux os.FileInfo, from time.Time) ([]domain.Usage, error) {
	var meta struct{ ID, Model string }
	if aux != nil {
		f, err := devinFile(filepath.Join(filepath.Dir(path), "meta.json"), aux)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		if err := json.NewDecoder(io.LimitReader(f, 1<<20)).Decode(&meta); err != nil {
			return nil, err
		}
	}
	session := cmp.Or(meta.ID, filepath.Base(filepath.Dir(path)))
	var rows []domain.Usage
	nodes := make(map[int64]int)
	err := devinLines(ctx, path, info, func(line []byte) {
		var e struct {
			Kind string
			At   json.RawMessage
			Node struct {
				ID      *int64
				Message struct {
					Role     string
					Metadata devinMetadata
				}
			}
		}
		if json.Unmarshal(line, &e) != nil || e.Kind != "node" || e.Node.ID == nil || e.Node.Message.Role != "assistant" {
			return
		}
		if u := r.cliRecord(session, meta.Model, *e.Node.ID, e.Node.Message.Metadata, devinTime(e.At), from); u != nil {
			if i, ok := nodes[*e.Node.ID]; ok {
				rows[i] = *u
				return
			}
			nodes[*e.Node.ID] = len(rows)
			rows = append(rows, *u)
		}
	})
	return rows, err
}

func (r *devinReader) cliDB(ctx context.Context, path string, from time.Time) ([]domain.Usage, error) {
	db, err := sqlite.Open(ctx, path, sqlite.OpenOptions{ReadOnly: true, BusyTimeout: time.Second})
	if err != nil {
		return nil, err
	}
	defer db.Close()
	var usage []domain.Usage
	var pos int64
	for {
		rows, err := db.Query(ctx, `SELECT m.row_id,m.session_id,m.node_id,m.created_at,coalesce(s.model,''),json_extract(m.chat_message,'$.metadata')
		FROM message_nodes m JOIN sessions s ON s.id=m.session_id
		WHERE m.row_id>? AND m.created_at>=? AND json_valid(m.chat_message) AND json_extract(m.chat_message,'$.role')='assistant'
		ORDER BY m.row_id LIMIT 256`, pos, from.Unix())
		if err != nil {
			return nil, err
		}
		for _, row := range rows.Values {
			var valid bool
			pos, valid = row[0].(int64)
			if !valid {
				return nil, os.ErrInvalid
			}
			session, _ := row[1].(string)
			node, ok := row[2].(int64)
			model, _ := row[4].(string)
			data, _ := row[5].(string)
			var meta devinMetadata
			if !ok || json.Unmarshal([]byte(data), &meta) != nil {
				continue
			}
			if u := r.cliRecord(session, model, node, meta, devinTime([]byte(fmt.Sprint(row[3]))), from); u != nil {
				usage = append(usage, *u)
			}
		}
		if len(rows.Values) < 256 {
			return usage, nil
		}
	}
}
