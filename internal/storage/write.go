package storage

import (
	"context"
	"slices"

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
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(b.AI.ReplacedCodexIDs) > 0 {
		s.days = nil
	}
	for _, a := range b.Sessions {
		s.invalidateDays(a.StartMS)
	}
	for _, k := range b.Keys {
		s.invalidateDays(k.MinuteMS)
	}
	for _, u := range b.AI.Usage {
		s.invalidateDays(u.AtMS)
	}
	if len(s.hours) > 0 {
		end := s.hours[len(s.hours)-1].EndMS
		if len(b.AI.ReplacedCodexIDs) > 0 ||
			slices.ContainsFunc(b.AI.Usage, func(u domain.Usage) bool { return u.AtMS < end }) ||
			slices.ContainsFunc(b.Keys, func(k domain.KeyMinute) bool { return k.MinuteMS < end }) ||
			slices.ContainsFunc(b.System, func(p domain.SystemPoint) bool { return p.AtMS < end }) {
			s.hours = nil
		}
	}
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
		return s.writeAI(tx, b.AI)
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

func (s *store) writeAI(tx *sqlite.Tx, page domain.AIPage) error {
	var cleared int64
	if len(page.Usage)+len(page.Quotas) > 0 {
		rows, err := tx.Query("SELECT cleared_ms FROM ai_history WHERE id=1")
		if err != nil {
			return err
		}
		cleared = rows.Values[0][0].(int64)
	}
	for _, id := range page.ReplacedCodexIDs {
		if _, err := tx.Execute("DELETE FROM ai_usage WHERE source='ai:codex' AND event_id=unhex(?)", id); err != nil {
			return err
		}
	}
	for _, u := range page.Usage {
		if cleared > 0 && u.AtMS <= cleared {
			continue
		}
		// An event replacement can move a usage record out of a cached interval.
		if len(s.days) > 0 || len(s.hours) > 0 {
			rows, err := tx.Query(`SELECT at_ms FROM ai_usage WHERE source=?1 AND event_id=CASE WHEN length(?2)=64 AND lower(hex(unhex(?2)))=?2 THEN unhex(?2) ELSE ?2 END`, u.Source, u.EventID)
			if err != nil {
				return err
			}
			if len(rows.Values) > 0 {
				old := rows.Values[0][0].(int64)
				s.invalidateDays(old)
				if len(s.hours) > 0 && old < s.hours[len(s.hours)-1].EndMS {
					s.hours = nil
				}
			}
		}
		if _, err := tx.Execute(`INSERT INTO ai_series(provider,account,agent,model,session_hash)
 VALUES(?,?,?,?,coalesce(?,'')) ON CONFLICT DO NOTHING`, u.Provider, u.Account, u.Agent, u.Model, value(u.SessionHash)); err != nil {
			return err
		}
		_, err := tx.Execute(`INSERT OR REPLACE INTO ai_usage(source,event_id,at_ms,series,
 input_tokens,output_tokens,cached_tokens,requests,reasoning_tokens,cache_write_tokens,estimated_usd_micros)
 VALUES(?1,CASE WHEN length(?2)=64 AND lower(hex(unhex(?2)))=?2 THEN unhex(?2) ELSE ?2 END,?3,
 (SELECT id FROM ai_series WHERE provider=?4 AND account=?5 AND agent=?6 AND model=?7 AND session_hash=coalesce(?8,'')),
 ?9,?10,?11,?12,?13,?14,?15)`, u.Source, u.EventID, u.AtMS, u.Provider, u.Account, u.Agent, u.Model,
			value(u.SessionHash), value(u.InputTokens), value(u.OutputTokens), value(u.CachedTokens), value(u.Requests), value(u.ReasoningTokens), value(u.CacheWriteTokens), value(u.EstimatedUSDMicros))
		if err != nil {
			return err
		}
	}
	for _, q := range page.Quotas {
		if cleared > 0 && q.AtMS <= cleared {
			continue
		}
		if _, err := tx.Execute(`INSERT INTO ai_quota_series(source,provider,account,scope) VALUES(?,?,?,?) ON CONFLICT DO NOTHING`, q.Source, q.Provider, q.Account, q.Scope); err != nil {
			return err
		}
		_, err := tx.Execute(`INSERT OR REPLACE INTO ai_quota(series,at_ms,balance_micros,currency,
  remaining,capacity,unit,used_pct,reset_ms,credit_limit,credits_left)
  VALUES((SELECT id FROM ai_quota_series WHERE source=? AND provider=? AND account=? AND scope=?),?,?,?,?,?,?,?,?,?,?)`, q.Source, q.Provider, q.Account, q.Scope, q.AtMS, value(q.BalanceMicros),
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
