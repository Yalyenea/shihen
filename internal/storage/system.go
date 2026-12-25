package storage

import (
	"strings"
	"time"

	"github.com/egoist/mygo/plugins/sqlite"
	"shihen/internal/domain"
)

// Keep the SQL projection in the same order as SystemSummary.Values.
var systemColumns = [...]string{
	"cpu_pct", "gpu_pct", "gpu_mem_used", "load1",
	"mem_used", "mem_total", "swap_used", "swap_total",
	"disk_used", "disk_total", "read_bps", "write_bps",
	"rx_bps", "tx_bps", "battery_pct",
}

var writeSystemSQL, readSystemSQL, rollupSystemSQL = systemQueries()

func systemQueries() (string, string, string) {
	cols := []string{"minute_ms", "at_ms"}
	updates := []string{"at_ms=max(at_ms, excluded.at_ms)"}
	fields := []string{"max(m.at_ms)"}
	for _, name := range systemColumns {
		for _, col := range []string{name + "_sum", name + "_n"} {
			cols = append(cols, col)
			updates = append(updates, col+"="+col+"+excluded."+col)
			fields = append(fields, "sum(m."+col+")")
		}
	}
	for _, col := range []string{"cpu_pct_peak", "mem_used_peak"} {
		cols = append(cols, col)
		updates = append(updates, col+"=coalesce(max("+col+",excluded."+col+"),"+col+",excluded."+col+")")
		fields = append(fields, "max(m."+col+")")
	}
	for _, col := range []string{"charging", "on_ac", "thermal"} {
		cols = append(cols, col)
		updates = append(updates, col+"=CASE WHEN excluded.at_ms>=at_ms THEN coalesce(excluded."+col+","+col+") ELSE "+col+" END")
		fields = append(fields, `(SELECT m2.`+col+` FROM samples m2 WHERE m2.minute_ms>lo-60000 AND m2.minute_ms<hi
		 AND m2.at_ms>=lo AND m2.at_ms<hi AND m2.`+col+` IS NOT NULL ORDER BY m2.minute_ms DESC LIMIT 1)`)
	}
	write := `INSERT INTO sys_metrics(` + strings.Join(cols, ",") + `) VALUES (?` + strings.Repeat(",?", len(cols)-1) + `)
	 ON CONFLICT(minute_ms) DO UPDATE SET ` + strings.Join(updates, ",")
	projection := strings.Join(fields, ",")
	join := ` FROM slots JOIN samples m ON m.minute_ms>lo-60000 AND m.minute_ms<hi
	 AND m.at_ms>=lo AND m.at_ms<hi`
	read := `, samples AS NOT MATERIALIZED (
	 SELECT * FROM sys_metrics WHERE rollup_start_ms IS NULL OR rollup_start_ms>=?
	) SELECT i,` + projection + join + " GROUP BY i"
	// Keep the last observed minute as the key to preserve the at_ms invariant.
	rollup := ", samples AS NOT MATERIALIZED (SELECT * FROM sys_metrics) SELECT max(m.minute_ms)," + projection + ",lo" + join + " GROUP BY lo"
	return write, read, rollup
}

func writeSystem(tx *sqlite.Tx, p domain.SystemPoint) error {
	s := p.Summary()
	minute := time.UnixMilli(s.AtMS).Truncate(time.Minute).UnixMilli()
	args := make([]any, 0, len(systemColumns)*2+7)
	args = append(args, minute, s.AtMS)
	for _, part := range s.Values() {
		args = append(args, part.Sum, part.Count)
	}
	args = append(args, value(s.PeakCPU), value(s.PeakMemory), value(s.Charging), value(s.OnAC), value(s.Thermal))
	_, err := tx.Execute(writeSystemSQL, args...)
	return err
}

func systemHour(r []any) *domain.SystemPoint {
	s := domain.SystemSummary{AtMS: r[1].(int64)}
	r = r[2:]
	for _, part := range s.Values() {
		part.Sum = r[0].(float64)
		part.Count = r[1].(int64)
		r = r[2:]
	}
	s.PeakCPU = optionalFloat(r[0])
	s.PeakMemory = optional[int64](r[1])
	s.Charging, s.OnAC, s.Thermal = flag(r[2]), flag(r[3]), optional[string](r[4])
	return s.Point()
}
