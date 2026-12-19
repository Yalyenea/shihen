package storage

import (
	"context"
	"time"

	"github.com/egoist/mygo/plugins/sqlite"
	"shihen/internal/domain"
)

func value[T any](p *T) any {
	if p == nil {
		return nil
	}
	return *p
}

func (s *store) Write(ctx context.Context, b domain.Batch) error {
	return s.db.TransactionFunc(ctx, func(tx *sqlite.Tx) error {
		for _, a := range b.Sessions {
			_, err := tx.Execute(`INSERT INTO app_usage(session_id,start_ms,end_ms,kind,app_id,app_name,switched)
    VALUES(?,?,?,?,?,?,?) ON CONFLICT(session_id) DO UPDATE SET end_ms=max(end_ms,excluded.end_ms)`,
				a.SessionID, a.StartMS, a.EndMS, a.Kind, value(a.AppID), value(a.AppName), a.Switched)
			if err != nil {
				return err
			}
		}
		for _, m := range b.Keys {
			if err := writeKeys(tx, m); err != nil {
				return err
			}
		}
		for _, p := range b.System {
			if err := writeSystem(tx, p); err != nil {
				return err
			}
		}
		for _, r := range b.AppResources {
			if err := writeAppResource(tx, r); err != nil {
				return err
			}
		}
		return writeAI(tx, b.AI)
	})
}

func writeKeys(tx *sqlite.Tx, m domain.KeyMinute) error {
	k := m.Counts
	_, err := tx.Execute(`INSERT INTO key_stats(minute_ms,observed_ms,alpha,digit,enter_key,backspace,modifier,shortcut,arrow,space,other)
 VALUES(?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(minute_ms) DO UPDATE SET
 observed_ms=observed_ms+excluded.observed_ms, alpha=alpha+excluded.alpha, digit=digit+excluded.digit,
 enter_key=enter_key+excluded.enter_key, backspace=backspace+excluded.backspace, modifier=modifier+excluded.modifier,
 shortcut=shortcut+excluded.shortcut, arrow=arrow+excluded.arrow, space=space+excluded.space, other=other+excluded.other`,
		m.MinuteMS, m.ObservedMS, k.Alpha, k.Digit, k.Enter, k.Backspace, k.Modifier, k.Shortcut, k.Arrow, k.Space, k.Other)
	if err != nil {
		return err
	}
	for i, n := range m.Chords {
		if n == 0 {
			continue
		}
		if _, err := tx.Execute(`INSERT INTO key_shortcut(minute_ms,chord,hits) VALUES(?,?,?)
   ON CONFLICT(minute_ms,chord) DO UPDATE SET hits=hits+excluded.hits`, m.MinuteMS, i+1, n); err != nil {
			return err
		}
	}
	for code, hits := range m.KeyCodes {
		if hits <= 0 || code < 0 || code > 255 {
			continue
		}
		if _, err := tx.Execute(`INSERT INTO key_code_stats(minute_ms,key_code,hits) VALUES(?,?,?)
   ON CONFLICT(minute_ms,key_code) DO UPDATE SET hits=hits+excluded.hits`, m.MinuteMS, code, hits); err != nil {
			return err
		}
	}
	for combo, hits := range m.Combos {
		if hits <= 0 || combo == "" {
			continue
		}
		if _, err := tx.Execute(`INSERT INTO key_combo_stats(minute_ms,combo,hits) VALUES(?,?,?)
   ON CONFLICT(minute_ms,combo) DO UPDATE SET hits=hits+excluded.hits`, m.MinuteMS, combo, hits); err != nil {
			return err
		}
	}
	return nil
}

func writeSystem(tx *sqlite.Tx, p domain.SystemPoint) error {
	minute := time.UnixMilli(p.AtMS).Truncate(time.Minute).UnixMilli()
	_, err := tx.Execute(`INSERT INTO sys_metrics(minute_ms,at_ms,cpu_pct,gpu_pct,gpu_mem_used,load1,mem_used,mem_total,swap_used,swap_total,
 disk_used,disk_total,read_bps,write_bps,rx_bps,tx_bps,battery_pct,charging,on_ac,thermal)
 VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(minute_ms) DO UPDATE SET
 at_ms=excluded.at_ms,cpu_pct=excluded.cpu_pct,gpu_pct=excluded.gpu_pct,gpu_mem_used=excluded.gpu_mem_used,load1=excluded.load1,
 mem_used=excluded.mem_used,mem_total=excluded.mem_total,swap_used=excluded.swap_used,swap_total=excluded.swap_total,
 disk_used=excluded.disk_used,disk_total=excluded.disk_total,read_bps=excluded.read_bps,write_bps=excluded.write_bps,
 rx_bps=excluded.rx_bps,tx_bps=excluded.tx_bps,battery_pct=excluded.battery_pct,charging=excluded.charging,
 on_ac=excluded.on_ac,thermal=excluded.thermal WHERE excluded.at_ms>=sys_metrics.at_ms`,
		minute, p.AtMS, value(p.CPUPct), value(p.GPUPct), value(p.GPUMemUsed), value(p.Load1), value(p.MemUsed), value(p.MemTotal),
		value(p.SwapUsed), value(p.SwapTotal), value(p.DiskUsed), value(p.DiskTotal), value(p.ReadBPS),
		value(p.WriteBPS), value(p.RxBPS), value(p.TxBPS), value(p.BatteryPct), value(p.Charging), value(p.OnAC), value(p.Thermal))
	return err
}

func writeAppResource(tx *sqlite.Tx, r domain.AppResourceMinute) error {
	if _, err := tx.Execute("INSERT INTO resource_apps(app_id,app_name) VALUES(?,?) ON CONFLICT DO NOTHING", r.AppID, r.Name); err != nil {
		return err
	}
	metric := func(kind domain.ResourceMask, v int64) any {
		if r.Omitted&kind != 0 {
			return nil
		}
		return v
	}
	_, err := tx.Execute(`INSERT INTO app_sys_metrics(minute_ms,app_key,omitted,samples,observed_ms,cpu_ms,gpu_ms,
 mem_bytes_sum,mem_bytes_max,disk_read_bytes,disk_write_bytes,net_rx_bytes,net_tx_bytes)
 VALUES(?,(SELECT id FROM resource_apps WHERE app_id=? AND app_name=?),?,?,?,?,?,?,?,?,?,?,?)
 ON CONFLICT(minute_ms,app_key,omitted) DO UPDATE SET
 samples=samples+excluded.samples,
 observed_ms=observed_ms+excluded.observed_ms,
 cpu_ms=cpu_ms+excluded.cpu_ms,
 gpu_ms=gpu_ms+excluded.gpu_ms,
 mem_bytes_sum=mem_bytes_sum+excluded.mem_bytes_sum,
 mem_bytes_max=max(mem_bytes_max,excluded.mem_bytes_max),
 disk_read_bytes=disk_read_bytes+excluded.disk_read_bytes,
 disk_write_bytes=disk_write_bytes+excluded.disk_write_bytes,
 net_rx_bytes=net_rx_bytes+excluded.net_rx_bytes,
 net_tx_bytes=net_tx_bytes+excluded.net_tx_bytes`,
		r.MinuteMS, r.AppID, r.Name, int64(r.Omitted), r.Samples, r.ObservedMS,
		metric(domain.CPU, r.CPUMS), metric(domain.GPU, r.GPUMS),
		metric(domain.Memory, r.MemBytesSum), metric(domain.Memory, r.MemBytesMax),
		metric(domain.Disk, r.DiskReadBytes), metric(domain.Disk, r.DiskWriteBytes),
		metric(domain.Network, r.NetRxBytes), metric(domain.Network, r.NetTxBytes))
	return err
}

func writeAI(tx *sqlite.Tx, page domain.AIPage) error {
	for _, id := range page.ReplacedCodexIDs {
		if _, err := tx.Execute("DELETE FROM ai_usage WHERE source='ai:codex' AND event_id=unhex(?)", id); err != nil {
			return err
		}
	}
	for _, u := range page.Usage {
		if _, err := tx.Execute(`INSERT INTO ai_series(provider,account,agent,model,session_hash)
 VALUES(?,?,?,?,coalesce(?,'')) ON CONFLICT DO NOTHING`, u.Provider, u.Account, u.Agent, u.Model, value(u.SessionHash)); err != nil {
			return err
		}
		_, err := tx.Execute(`INSERT OR REPLACE INTO ai_usage(source,event_id,at_ms,series,
 input_tokens,output_tokens,cached_tokens,requests,cost_usd_micros,cost_kind,reasoning_tokens,credits,cache_write_tokens)
 VALUES(?1,CASE WHEN length(?2)=64 AND lower(hex(unhex(?2)))=?2 THEN unhex(?2) ELSE ?2 END,?3,
 (SELECT id FROM ai_series WHERE provider=?4 AND account=?5 AND agent=?6 AND model=?7 AND session_hash=coalesce(?8,'')),
 ?9,?10,?11,?12,?13,?14,?15,?16,?17)`, u.Source, u.EventID, u.AtMS, u.Provider, u.Account, u.Agent, u.Model,
			value(u.SessionHash), value(u.InputTokens), value(u.OutputTokens), value(u.CachedTokens), value(u.Requests), value(u.CostUSDMicros), value(u.CostKind), value(u.ReasoningTokens), value(u.Credits), value(u.CacheWriteTokens))
		if err != nil {
			return err
		}
	}
	for _, q := range page.Quotas {
		_, err := tx.Execute(`INSERT OR REPLACE INTO ai_quota(source,provider,account,scope,at_ms,balance_micros,currency,
  remaining,capacity,unit,used_pct,reset_ms,credit_limit,credits_left) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, q.Source, q.Provider, q.Account, q.Scope, q.AtMS, value(q.BalanceMicros),
			value(q.Currency), value(q.Remaining), value(q.Capacity), value(q.Unit), value(q.UsedPct), value(q.ResetMS), value(q.CreditLimit), value(q.CreditsLeft))
		if err != nil {
			return err
		}
	}
	for _, c := range page.Cursors {
		_, err := tx.Execute(`INSERT INTO ai_cursor(source,stream_hash,generation,position,updated_ms)
   VALUES(?,?,?,?,?) ON CONFLICT(source,stream_hash) DO UPDATE SET
   generation=excluded.generation,position=excluded.position,updated_ms=excluded.updated_ms`,
			c.Source, c.StreamHash, c.Generation, c.Position, c.UpdatedMS)
		if err != nil {
			return err
		}
	}
	return nil
}
