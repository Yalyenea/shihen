package collector

import (
	"cmp"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo/plugins/sqlite"
	"shihen/internal/domain"
)

type devinACP struct {
	Input  *int64 `json:"cognition.ai/inputTokens"`
	Output *int64 `json:"cognition.ai/outputTokens"`
	Read   *int64 `json:"cognition.ai/cachedReadTokens"`
	Write  *int64 `json:"cognition.ai/cachedWriteTokens"`
	Model  string `json:"cognition.ai/model"`
}

type devinDesktopSession struct {
	ID, SessionID, Model string
	Session              string          `json:"session_id"`
	Created              json.RawMessage `json:"created_at"`
	CreatedAt            json.RawMessage
	Updated              json.RawMessage `json:"updated_at"`
	UpdatedAt            json.RawMessage
	acp, legacy          devinMetrics
	hasInput             bool
	at                   time.Time
}

func (s *devinDesktopSession) ingest(data []byte, kind string) {
	type notification struct {
		devinACP
		SessionUpdate, SessionID string
		Meta                     *devinACP `json:"_meta"`
		Timestamp                json.RawMessage
		Created                  json.RawMessage `json:"created_at"`
		CreatedAt                json.RawMessage
		Metadata                 devinMetadata
		Content                  struct{ Metadata devinMetadata }
		Metrics                  *devinMetrics
	}
	var event struct {
		notification
		Nested *notification `json:"notification"`
	}
	if json.Unmarshal(data, &event) != nil {
		return
	}
	n := event.notification
	if event.Nested != nil {
		n = *event.Nested
	}
	if n.SessionID != "" {
		s.SessionID = n.SessionID
	}
	m := n.devinACP
	if n.Meta != nil {
		m = *n.Meta
	}
	if m.Input != nil || m.Output != nil || m.Read != nil || m.Write != nil {
		if cmp.Or(n.SessionUpdate, kind) != "usage_update" {
			return
		}
		// ACP reports the latest prompt including cache reads, but output
		// increments per update. ACU-only events carry no usable token count.
		if m.Input != nil {
			s.hasInput = true
			s.acp.Input = *m.Input
		}
		if m.Read != nil {
			s.acp.Read = *m.Read
		}
		if m.Write != nil {
			s.acp.Write = *m.Write
		}
		if m.Output != nil && *m.Output >= 0 {
			s.acp.Output += *m.Output
		}
	} else {
		meta := n.Metadata
		if n.Content.Metadata.Metrics != nil || n.Content.Metadata.devinMetrics != (devinMetrics{}) {
			meta = n.Content.Metadata
		}
		v := meta.devinMetrics
		if metrics := cmp.Or(meta.Metrics, n.Metrics); metrics != nil {
			v = *metrics
		}
		if v == (devinMetrics{}) || v.Input < 0 || v.Read < 0 || v.Output < 0 || v.Write < 0 {
			return
		}
		s.legacy.Input += v.Input
		s.legacy.Read += v.Read
		s.legacy.Write += v.Write
		s.legacy.Output += v.Output
	}
	s.Model = devinModel(m.Model, n.Content.Metadata.Model, n.Metadata.Model, s.Model)
	for _, raw := range []json.RawMessage{n.Content.Metadata.Created, n.Metadata.Created, n.Created, n.CreatedAt, n.Timestamp} {
		if t := devinTime(raw); !t.IsZero() {
			s.at = t
			break
		}
	}
}

func (r *devinReader) desktop(ctx context.Context, path string, info, aux os.FileInfo, from time.Time) ([]domain.Usage, error) {
	var s devinDesktopSession
	if filepath.Ext(path) == ".db" {
		if err := s.readDB(ctx, path); err != nil {
			return nil, err
		}
	} else if err := devinLines(ctx, path, info, func(line []byte) { s.ingest(line, "") }); err != nil {
		return nil, err
	}
	for _, raw := range []json.RawMessage{s.Updated, s.UpdatedAt, s.Created, s.CreatedAt} {
		if s.at.IsZero() {
			s.at = devinTime(raw)
		}
	}
	if s.at.IsZero() {
		s.at = info.ModTime()
		if aux != nil && aux.ModTime().After(s.at) {
			s.at = aux.ModTime()
		}
	}
	metrics := s.legacy
	if s.acp != (devinMetrics{}) {
		metrics = s.acp
		if s.hasInput {
			metrics.Read = min(metrics.Read, metrics.Input)
			metrics.Input -= metrics.Read
		} else if metrics.Write == 0 && metrics.Output == 0 {
			return nil, nil
		}
	}
	session := cmp.Or(s.SessionID, s.Session, s.ID, strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)))
	if u := r.record(session, devinModel(s.Model), "", s.at, metrics, from); u != nil {
		return []domain.Usage{*u}, nil
	}
	return nil, nil
}

func (s *devinDesktopSession) readDB(ctx context.Context, path string) error {
	db, err := sqlite.Open(ctx, path, sqlite.OpenOptions{ReadOnly: true, BusyTimeout: time.Second})
	if err != nil {
		return err
	}
	defer db.Close()
	tables, err := db.Query(ctx, "SELECT name FROM sqlite_schema WHERE name='meta'")
	if err != nil {
		return err
	}
	if len(tables.Values) > 0 {
		rows, err := db.Query(ctx, "SELECT value FROM meta WHERE key='info'")
		if err != nil {
			return err
		}
		if len(rows.Values) > 0 {
			if data, ok := rows.Values[0][0].(string); ok {
				_ = json.Unmarshal([]byte(data), s)
			}
		}
	}
	pos := int64(-1)
	for {
		rows, err := db.Query(ctx, "SELECT position,kind,payload FROM messages WHERE position>? ORDER BY position LIMIT 32", pos)
		if err != nil {
			return err
		}
		for _, row := range rows.Values {
			var valid bool
			pos, valid = row[0].(int64)
			if !valid {
				return os.ErrInvalid
			}
			kind, _ := row[1].(string)
			if payload, ok := row[2].(string); ok {
				s.ingest([]byte(payload), kind)
			}
		}
		if len(rows.Values) < 32 {
			return nil
		}
	}
}
