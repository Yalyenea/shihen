package storage

import (
	"context"
	"slices"
	"strings"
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
	for _, d := range b.AI.Daily {
		s.invalidateDays(d.StartMS - (24 * time.Hour).Milliseconds())
	}
	for _, u := range b.AI.Usage {
		s.invalidateDays(u.AtMS)
	}
	if len(s.intervals) > 0 {
		end := s.intervals[len(s.intervals)-1].EndMS
		if len(b.AI.ReplacedCodexIDs) > 0 ||
			slices.ContainsFunc(b.AI.Quotas, func(q domain.Quota) bool { return q.AtMS < end }) ||
			slices.ContainsFunc(b.AI.Usage, func(u domain.Usage) bool { return u.AtMS < end }) ||
			slices.ContainsFunc(b.Keys, func(k domain.KeyMinute) bool { return k.MinuteMS < end }) ||
			slices.ContainsFunc(b.System, func(p domain.SystemPoint) bool { return p.AtMS < end }) {
			s.intervals = nil
		}
	}
	return s.db.TransactionFunc(ctx, func(tx *sqlite.Tx) error {
		for _, a := range b.Sessions {
			_, err := tx.Execute(`INSERT INTO app_usage(session_id,start_ms,end_ms,kind,app_id,app_name,switched,resource_id)
    VALUES(?,?,?,?,?,?,?,?) ON CONFLICT(session_id) DO UPDATE SET end_ms=max(end_ms,excluded.end_ms)`,
				a.SessionID, a.StartMS, a.EndMS, a.Kind, value(a.AppID), value(a.AppName), a.Switched, value(a.ResourceID))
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
		// A block uses 16 parameters per row, below even SQLite's older 999-variable limit.
		for block := range slices.Chunk(b.AppResources, 60) {
			if err := writeAppResources(tx, block); err != nil {
				return err
			}
		}
		if err := writeLoadEvents(tx, b.Anomalies); err != nil {
			return err
		}
		if err := writeAgents(tx, b); err != nil {
			return err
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

func writeAppResources(tx *sqlite.Tx, block []domain.AppResourceMinute) error {
	names := make([]any, 0, 2*len(block))
	rows := make([]any, 0, 16*len(block))
	for _, r := range block {
		names = append(names, r.AppID, r.Name)
		metric := func(kind domain.ResourceMask, v int64) any {
			if r.Omitted&kind != 0 {
				return nil
			}
			return v
		}
		rows = append(rows, r.MinuteMS, r.AppID, r.Name, int64(r.Omitted), r.Samples, r.ObservedMS,
			metric(domain.CPU, r.CPUMS), metric(domain.GPU, r.GPUMS),
			metric(domain.Memory, r.MemBytesSum), metric(domain.Memory, r.MemBytesMax),
			metric(domain.Disk, r.DiskReadBytes), metric(domain.Disk, r.DiskWriteBytes),
			metric(domain.Network, r.NetRxBytes), metric(domain.Network, r.NetTxBytes), r.FirstMinute, r.LastMinute)
	}
	values := func(group string) string { return strings.TrimSuffix(strings.Repeat(group+",", len(block)), ",") }
	if _, err := tx.Execute("INSERT INTO resource_apps(app_id,app_name) VALUES "+values("(?,?)")+" ON CONFLICT DO NOTHING", names...); err != nil {
		return err
	}
	_, err := tx.Execute(`WITH readings(minute_ms,app_id,app_name,omitted,samples,observed_ms,cpu_ms,gpu_ms,
 mem_bytes_sum,mem_bytes_max,disk_read_bytes,disk_write_bytes,net_rx_bytes,net_tx_bytes,first_minute,last_minute)
 AS (VALUES `+values("(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)")+`)
 INSERT INTO app_sys_metrics(minute_ms,app_key,omitted,samples,observed_ms,cpu_ms,gpu_ms,
 mem_bytes_sum,mem_bytes_max,disk_read_bytes,disk_write_bytes,net_rx_bytes,net_tx_bytes,first_minute,last_minute)
 SELECT minute_ms,id,omitted,samples,observed_ms,cpu_ms,gpu_ms,
 mem_bytes_sum,mem_bytes_max,disk_read_bytes,disk_write_bytes,net_rx_bytes,net_tx_bytes,first_minute,nullif(last_minute,0)
 FROM readings LEFT JOIN resource_apps USING(app_id,app_name) WHERE true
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
 net_tx_bytes=net_tx_bytes+excluded.net_tx_bytes,
 first_minute=min(coalesce(first_minute,0),excluded.first_minute),
 last_minute=nullif(max(coalesce(last_minute,0),coalesce(excluded.last_minute,0)),0)`, rows...)
	return err
}

func (s *store) writeAI(tx *sqlite.Tx, page domain.AIPage) error {
	var cleared int64
	if len(page.Daily)+len(page.Usage)+len(page.Quotas) > 0 {
		rows, err := tx.Query("SELECT cleared_ms FROM ai_history WHERE id=1")
		if err != nil {
			return err
		}
		cleared = rows.Values[0][0].(int64)
	}
	for _, d := range page.Daily {
		if cleared > 0 && d.StartMS <= cleared {
			continue
		}
		// Calendar dates shift across timezones; drop overlapping spans for the
		// same model so a timezone change replaces rather than double-counts.
		if _, err := tx.Execute(`DELETE FROM ai_daily WHERE model=? AND start_ms<? AND end_ms>? AND start_ms!=?`,
			d.Model, d.EndMS, d.StartMS, d.StartMS); err != nil {
			return err
		}
		if _, err := tx.Execute(`INSERT INTO ai_daily(start_ms,end_ms,model,tokens) VALUES(?,?,?,?)
 ON CONFLICT(start_ms,model) DO UPDATE SET tokens=excluded.tokens,end_ms=excluded.end_ms WHERE tokens!=excluded.tokens OR end_ms!=excluded.end_ms`, d.StartMS, d.EndMS, d.Model, d.Tokens); err != nil {
			return err
		}
	}
	for _, id := range page.ReplacedCodexIDs {
		if _, err := tx.Execute("DELETE FROM ai_usage WHERE substr(event_id,1,8)=substr(unhex(?1),1,8) AND source='ai:codex' AND event_id=unhex(?1)", id); err != nil {
			return err
		}
	}
	for _, u := range page.Usage {
		if cleared > 0 && u.AtMS <= cleared {
			continue
		}
		if _, err := tx.Execute(`INSERT INTO ai_series(provider,account,agent,model,session_hash)
 VALUES(?,?,?,?,coalesce(?,'')) ON CONFLICT DO NOTHING`, u.Provider, u.Account, u.Agent, u.Model, value(u.SessionHash)); err != nil {
			return err
		}
		// A sealed group has no individual keys. Replaying any part of it
		// would count the same tokens twice. Other sessions may still backfill.
		keys, err := tx.Query(`SELECT id,EXISTS(SELECT 1 FROM ai_usage
 WHERE series=s.id AND at_ms/1800000=?6/1800000 AND source=?7 AND event_id IS NULL)
 FROM ai_series s WHERE provider=?1 AND account=?2 AND agent=?3 AND model=?4 AND session_hash=coalesce(?5,'')`,
			u.Provider, u.Account, u.Agent, u.Model, value(u.SessionHash), u.AtMS, u.Source)
		if err != nil {
			return err
		}
		if keys.Values[0][1].(int64) != 0 {
			continue
		}
		// The short index only narrows candidates. Match the complete event ID
		// and source before reusing a row, including during replay and backfill.
		rows, err := tx.Query(`WITH event(id) AS (VALUES(CASE WHEN length(?2)=64 AND lower(hex(unhex(?2)))=?2 THEN unhex(?2) ELSE ?2 END))
		 SELECT rowid,at_ms FROM ai_usage WHERE substr(event_id,1,8)=substr((SELECT id FROM event),1,8)
		 AND source=?1 AND event_id=(SELECT id FROM event)`, u.Source, u.EventID)
		if err != nil {
			return err
		}
		var rowID any
		if len(rows.Values) > 0 {
			rowID = rows.Values[0][0]
			old := rows.Values[0][1].(int64)
			s.invalidateDays(old)
			if len(s.intervals) > 0 && old < s.intervals[len(s.intervals)-1].EndMS {
				s.intervals = nil
			}
		}
		_, err = tx.Execute(`INSERT OR REPLACE INTO ai_usage(rowid,source,event_id,at_ms,series,
 input_tokens,output_tokens,cached_tokens,requests,reasoning_tokens,cache_write_tokens)
 VALUES(?11,?1,CASE WHEN length(?2)=64 AND lower(hex(unhex(?2)))=?2 THEN unhex(?2) ELSE ?2 END,?3,
 ?4,?5,?6,?7,?8,?9,?10)`, u.Source, u.EventID, u.AtMS, keys.Values[0][0],
			value(u.InputTokens), value(u.OutputTokens), value(u.CachedTokens), value(u.Requests), value(u.ReasoningTokens), value(u.CacheWriteTokens), rowID)
		if err != nil {
			return err
		}
	}
	var earliest int64
	for _, q := range page.Quotas {
		if cleared > 0 && q.AtMS <= cleared {
			continue
		}
		if earliest == 0 || q.AtMS < earliest {
			earliest = q.AtMS
		}
		if _, err := tx.Execute(`INSERT INTO ai_quota_series(source,provider,account,scope) VALUES(?,?,?,?) ON CONFLICT DO NOTHING`, q.Source, q.Provider, q.Account, q.Scope); err != nil {
			return err
		}
		args := []any{value(q.ResetMS), value(q.Remaining), value(q.BalanceMicros), value(q.CreditsLeft), value(q.Currency), value(q.Capacity), value(q.Unit), value(q.UsedPct), value(q.CreditLimit)}
		const fields = "reset_ms,remaining,balance_micros,credits_left,currency,capacity,unit,used_pct,credit_limit"
		state, err := tx.Query("SELECT id FROM ai_quota_state WHERE ("+fields+") IS (?,?,?,?,?,?,?,?,?)", args...)
		if err != nil {
			return err
		}
		var id int64
		if len(state.Values) > 0 {
			id = state.Values[0][0].(int64)
		} else {
			res, err := tx.Execute("INSERT INTO ai_quota_state("+fields+") VALUES (?,?,?,?,?,?,?,?,?)", args...)
			if err != nil {
				return err
			}
			id = res.LastInsertID
		}
		_, err = tx.Execute(`INSERT OR REPLACE INTO ai_quota(series,at_ms,state)
 VALUES((SELECT id FROM ai_quota_series WHERE source=? AND provider=? AND account=? AND scope=?),?,?)`, q.Source, q.Provider, q.Account, q.Scope, q.AtMS, id)
		if err != nil {
			return err
		}
	}
	if earliest > 0 {
		// Revisit the affected half hour if a log arrives after compaction.
		start := quotaSlot(time.UnixMilli(earliest)).UnixMilli()
		if _, err := tx.Execute("UPDATE ai_history SET quota_before_ms=?1 WHERE id=1 AND quota_before_ms>?1", max(1, start)); err != nil {
			return err
		}
	}
	for _, c := range page.Cursors {
		_, err := tx.Execute(`INSERT INTO ai_cursor(source,stream_hash,generation,position,updated_ms)
   VALUES(?1,CASE WHEN length(?2)=64 AND lower(hex(unhex(?2)))=?2 THEN unhex(?2) ELSE ?2 END,?3,?4,?5)
   ON CONFLICT(source,stream_hash) DO UPDATE SET
   generation=excluded.generation,position=excluded.position,updated_ms=excluded.updated_ms`,
			c.Source, c.StreamHash, c.Generation, c.Position, c.UpdatedMS)
		if err != nil {
			return err
		}
	}
	return nil
}
