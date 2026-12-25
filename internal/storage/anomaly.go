package storage

import (
	"context"

	"github.com/egoist/mygo/plugins/sqlite"
	"shihen/internal/domain"
)

func writeLoadEvents(tx *sqlite.Tx, events []domain.LoadEvent) error {
	for _, e := range events {
		if _, err := tx.Execute(`INSERT INTO system_anomaly(start_ms,kind,end_ms,peak_ms,peak,app_name,app_value)
 VALUES(?,?,?,?,?,?,?) ON CONFLICT(start_ms,kind) DO UPDATE SET
 end_ms=excluded.end_ms,peak_ms=excluded.peak_ms,peak=excluded.peak,app_name=excluded.app_name,app_value=excluded.app_value
 WHERE excluded.end_ms>=end_ms AND excluded.peak>=peak`, e.StartMS, e.Kind, e.EndMS, e.PeakMS, e.Peak, e.AppName, e.AppValue); err != nil {
			return err
		}
	}
	return nil
}

func (s *store) readLoadEvents(ctx context.Context, h *domain.History) error {
	rows, err := s.db.Query(ctx, `SELECT start_ms,kind,end_ms,peak_ms,peak,app_name,app_value
 FROM system_anomaly WHERE peak_ms>=? AND peak_ms<? ORDER BY peak_ms DESC,kind`, h.Window.FromMS, h.Window.ToMS)
	if err != nil {
		return err
	}
	for _, r := range rows.Values {
		h.Anomalies = append(h.Anomalies, domain.LoadEvent{
			StartMS: r[0].(int64), Kind: r[1].(string), EndMS: r[2].(int64),
			PeakMS: r[3].(int64), Peak: r[4].(float64),
			AppName: r[5].(string), AppValue: r[6].(float64),
		})
	}
	return nil
}
