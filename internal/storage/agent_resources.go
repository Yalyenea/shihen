package storage

import (
	"context"

	"github.com/egoist/mygo/plugins/sqlite"
	"shihen/internal/domain"
)

func writeAgents(tx *sqlite.Tx, b domain.Batch) error {
	for _, p := range b.AgentReadings {
		if _, err := tx.Execute("INSERT OR REPLACE INTO ai_space VALUES(?,?,?)", p.AtMS, p.Agent, p.Bytes); err != nil {
			return err
		}
	}
	for _, a := range b.AgentAlerts {
		if _, err := tx.Execute(`INSERT INTO ai_alert VALUES(?,?,?,?,?,?,?)
 ON CONFLICT(start_ms,agent,kind) DO UPDATE SET end_ms=excluded.end_ms, peak=excluded.peak,
 process=excluded.process, process_value=excluded.process_value WHERE excluded.end_ms>=ai_alert.end_ms`, a.StartMS, a.Agent, a.Kind, a.EndMS, a.Peak, a.Process, a.ProcessValue); err != nil {
			return err
		}
		if a.Kind != domain.AgentDisk && a.Kind != domain.AgentGrowth {
			continue
		}
		sql := `INSERT INTO ai_active_alert(agent,kind,start_ms) VALUES(?,?,?)
 ON CONFLICT(agent,kind) DO UPDATE SET start_ms=excluded.start_ms`
		if a.Resolved {
			sql = "DELETE FROM ai_active_alert WHERE agent=? AND kind=? AND start_ms=?"
		}
		if _, err := tx.Execute(sql, a.Agent, a.Kind, a.StartMS); err != nil {
			return err
		}
	}
	return nil
}

func (s *store) ReadAgentSpace(ctx context.Context, from int64) ([]domain.AgentReading, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rows, err := s.db.Query(ctx, "SELECT at_ms,agent,bytes FROM ai_space WHERE at_ms>=? ORDER BY at_ms", from)
	if err != nil {
		return nil, err
	}
	out := make([]domain.AgentReading, 0, len(rows.Values))
	for _, r := range rows.Values {
		out = append(out, domain.AgentReading{AtMS: r[0].(int64), Agent: r[1].(string), Bytes: r[2].(int64)})
	}
	return out, nil
}

// A scan can measure size but lack a 24-hour baseline. Only a confirmed
// recovery ends an event. Merging historical backups never reopens one.
func (s *store) LastStorageAlerts(ctx context.Context, from int64) ([]domain.AgentAlert, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.agentAlerts(ctx, "JOIN ai_active_alert USING(start_ms,agent,kind) WHERE end_ms>=?", from)
}

func (s *store) agentAlerts(ctx context.Context, filter string, args ...any) ([]domain.AgentAlert, error) {
	rows, err := s.db.Query(ctx, `SELECT start_ms,agent,kind,end_ms,peak,process,process_value FROM ai_alert `+filter, args...)
	if err != nil {
		return nil, err
	}
	alerts := make([]domain.AgentAlert, 0, len(rows.Values))
	for _, r := range rows.Values {
		alerts = append(alerts, domain.AgentAlert{StartMS: r[0].(int64), Agent: r[1].(string), Kind: r[2].(string), EndMS: r[3].(int64), Peak: r[4].(float64), Process: r[5].(string), ProcessValue: r[6].(float64)})
	}
	return alerts, nil
}
