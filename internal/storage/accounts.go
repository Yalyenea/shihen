package storage

import (
	"context"
	"encoding/json"

	"github.com/egoist/mygo/plugins/sqlite"
	"shihen/internal/domain"
)

func (s *store) ListAccounts(ctx context.Context) ([]domain.APIAccount, error) {
	rows, err := s.db.Query(ctx, `SELECT id,provider,name,project_id,env_var,enabled,endpoint,local_agents FROM api_accounts ORDER BY rowid`)
	if err != nil {
		return nil, err
	}
	accounts := make([]domain.APIAccount, 0, len(rows.Values))
	for _, r := range rows.Values {
		accounts = append(accounts, domain.APIAccount{
			ID: r[0].(string), Provider: r[1].(string), Name: r[2].(string),
			ProjectID: r[3].(string), EnvVar: r[4].(string), Enabled: r[5].(int64) != 0, Endpoint: r[6].(string), LocalAgents: r[7].(string),
		})
	}
	return accounts, nil
}

func accountStatement(a domain.APIAccount) sqlite.Statement {
	return sqlite.Statement{
		SQL: `INSERT INTO api_accounts(id,provider,name,project_id,env_var,enabled,endpoint,local_agents)
 VALUES(?,?,?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET
 provider=excluded.provider,name=excluded.name,project_id=excluded.project_id,
 env_var=excluded.env_var,enabled=excluded.enabled,endpoint=excluded.endpoint,local_agents=excluded.local_agents`,
		Args: []any{a.ID, a.Provider, a.Name, a.ProjectID, a.EnvVar, a.Enabled, a.Endpoint, a.LocalAgents},
	}
}

func (s *store) SaveAccount(ctx context.Context, a domain.APIAccount) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	stmt := accountStatement(a)
	_, err := s.db.Execute(ctx, stmt.SQL, stmt.Args...)
	return err
}

// ResetAccount changes the billing identity without reordering the account or
// exposing reports from the previous identity under the new settings.
func (s *store) ResetAccount(ctx context.Context, a domain.APIAccount) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.db.Transaction(ctx, []sqlite.Statement{
		{SQL: "DELETE FROM api_samples WHERE account_id=?", Args: []any{a.ID}},
		{SQL: "DELETE FROM api_days WHERE account_id=?", Args: []any{a.ID}},
		accountStatement(a),
	})
	return err
}

func (s *store) DeleteAccount(ctx context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.db.Execute(ctx, "DELETE FROM api_accounts WHERE id=?", id)
	return err
}

// A report is a snapshot. Refreshes replace each reported day's complete totals,
// so overlapping sync windows cannot count the same model or cost twice.
func (s *store) SaveReport(ctx context.Context, id string, report domain.APIReport) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.db.TransactionFunc(ctx, func(tx *sqlite.Tx) error {
		rows, err := tx.Query(`SELECT max(cleared_ms+1, api_pruned_ms),
 (SELECT max(at_ms) FROM api_samples WHERE account_id=?) FROM ai_history WHERE id=1`, id)
		if err != nil {
			return err
		}
		cutoff := rows.Values[0][0].(int64)
		latest, _ := rows.Values[0][1].(int64)
		if report.AtMS < cutoff || report.AtMS < latest {
			return nil
		}
		balances, err := json.Marshal(report.Balances)
		if err != nil {
			return err
		}
		windows, err := json.Marshal(report.Windows)
		if err != nil {
			return err
		}
		if _, err = tx.Execute(`INSERT OR REPLACE INTO api_samples(account_id,at_ms,balances,
 key_limit_micros,key_remaining_micros,daily_micros,weekly_micros,monthly_micros,plan,windows,has_days,env_tag) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`,
			id, report.AtMS, string(balances), value(report.KeyLimitMicros), value(report.KeyRemainingMicros),
			value(report.DailyMicros), value(report.WeeklyMicros), value(report.MonthlyMicros), report.Plan, string(windows), len(report.Days) > 0, report.EnvTag); err != nil {
			return err
		}
		for _, d := range report.Days {
			// A billing day that overlaps the clear boundary cannot be split safely.
			if d.StartMS < cutoff {
				continue
			}
			models, err := json.Marshal(d.Models)
			if err != nil {
				return err
			}
			if _, err = tx.Execute(`INSERT OR REPLACE INTO api_days(account_id,start_ms,currency,cost_micros,models)
 VALUES(?,?,?,?,?)`, id, d.StartMS, d.Currency, value(d.CostMicros), string(models)); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *store) ReadReport(ctx context.Context, id string, sinceMS int64) (domain.APIReport, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rows, err := s.db.Query(ctx, `SELECT at_ms,balances,key_limit_micros,key_remaining_micros,daily_micros,weekly_micros,monthly_micros,plan,windows,has_days,env_tag
 FROM api_samples WHERE account_id=? ORDER BY at_ms DESC LIMIT 1`, id)
	if err != nil || len(rows.Values) == 0 {
		return domain.APIReport{}, err
	}
	r := rows.Values[0]
	report := domain.APIReport{
		AtMS:           r[0].(int64),
		Plan:           r[7].(string),
		EnvTag:         r[10].(string),
		KeyLimitMicros: optional[int64](r[2]), KeyRemainingMicros: optional[int64](r[3]),
		DailyMicros: optional[int64](r[4]), WeeklyMicros: optional[int64](r[5]), MonthlyMicros: optional[int64](r[6]),
	}
	if err := json.Unmarshal([]byte(r[1].(string)), &report.Balances); err != nil {
		return domain.APIReport{}, err
	}
	if err := json.Unmarshal([]byte(r[8].(string)), &report.Windows); err != nil {
		return domain.APIReport{}, err
	}
	// Balance and usage permissions can change independently. Retain historical
	// days, but never attach them to a sample that had no usage access.
	if r[9].(int64) == 0 {
		return report, nil
	}
	rows, err = s.db.Query(ctx, `SELECT start_ms,currency,cost_micros,models FROM api_days
 WHERE account_id=? AND start_ms>=? ORDER BY start_ms`, id, sinceMS)
	if err != nil {
		return domain.APIReport{}, err
	}
	for _, row := range rows.Values {
		d := domain.APIDay{StartMS: row[0].(int64), Currency: row[1].(string), CostMicros: optional[int64](row[2])}
		if err := json.Unmarshal([]byte(row[3].(string)), &d.Models); err != nil {
			return domain.APIReport{}, err
		}
		report.Days = append(report.Days, d)
	}
	return report, nil
}
