package remote

import (
	"runtime"
	"slices"
	"time"

	"shihen/internal/domain"
)

const (
	LocalID = "local"
	TotalID = "total"
)

type sourceStamp struct {
	id string
	at int64
}

type Row struct {
	Device
	OS     string
	Info   DeviceInfo
	Err    error
	LastMS int64
	Recent []domain.SystemPoint
}

func (r Row) Latest() *domain.SystemPoint {
	if len(r.Recent) == 0 || r.Err != nil || r.Paused {
		return nil
	}
	return &r.Recent[len(r.Recent)-1]
}

type View struct {
	SharingUsage bool
	Rows         []Row
	Total        Row
	Online       int
	Share        string
	Sharing      bool
	Err          error
}

// Use the viewer's clock for the entire plot, including after a clock jump.
func appendPoint(points []domain.SystemPoint, p domain.SystemPoint) []domain.SystemPoint {
	if len(points) > 0 && p.AtMS < points[len(points)-1].AtMS {
		points = nil
	}
	cutoff := p.AtMS - domain.RecentSpan.Milliseconds()
	for len(points) > 0 && points[0].AtMS < cutoff {
		points = points[1:]
	}
	// Bound the buffer even if a peer writes faster than the requested interval.
	if n := len(points); n > 0 && p.AtMS/500 == points[n-1].AtMS/500 {
		// Published slices share the immutable prefix. A replacement, unlike
		// an append, must detach before writing a previously published element.
		points = slices.Clip(points[:n-1])
	}
	return append(points, p)
}

func (c *connection) fresh(now time.Time) bool {
	if c == nil || c.err != nil || len(c.points) == 0 {
		return false
	}
	last := c.points[len(c.points)-1]
	age := now.UnixMilli() - last.AtMS
	return age >= -5000 && age <= max(8000, last.Refresh.MaxGap().Milliseconds())
}

// Use the same live endpoint for the comparison, alerts and their click target.
// Prefer an opted-in endpoint when a machine was added under several aliases.
func (m *Monitor) duplicateLocked(c *connection, now time.Time) bool {
	if c.boot == "" {
		return false
	}
	var first *connection
	for _, d := range m.cfg.Devices {
		other := m.active[d.ID]
		if d.Paused || other == nil || other.boot != c.boot || !other.fresh(now) {
			continue
		}
		if d.Alert {
			return other != c
		}
		if first == nil {
			first = other
		}
	}
	return first != nil && first != c
}

func (m *Monitor) View(now time.Time, snap *domain.Snapshot) View {
	m.mu.Lock()
	defer m.mu.Unlock()
	v := View{SharingUsage: m.server != nil && m.sharingUsage, Rows: make([]Row, 0, len(m.cfg.Devices)+1), Share: m.cfg.Share, Sharing: m.server != nil, Err: m.loadErr}
	if v.Err == nil {
		v.Err = m.shareErr
	}
	v.Total.ID = TotalID
	local := Row{Device: Device{ID: LocalID}, OS: runtime.GOOS, Info: m.info}
	if m.phone != nil {
		local.Recent = slices.Clip(m.phone.points)
	} else if snap != nil {
		local.Recent = snap.Recent
	}
	if p := local.Latest(); p != nil {
		local.LastMS = p.AtMS
		if age := now.UnixMilli() - p.AtMS; age < -5000 || age > p.Refresh.MaxGap().Milliseconds() {
			local.Recent = nil
		}
	}
	v.Rows = append(v.Rows, local)
	for _, d := range m.cfg.Devices {
		row := Row{Device: d}
		if c := m.active[d.ID]; c != nil {
			row.OS, row.Err, row.Info = c.os, c.err, c.info
			if n := len(c.points); n > 0 {
				last := c.points[n-1]
				row.LastMS = last.AtMS
				switch {
				case row.Err != nil:
				case !c.fresh(now):
					row.Err = ErrTimeout
				case m.duplicateLocked(c, now):
					row.Err = ErrDuplicate
				default:
					row.Recent = slices.Clip(c.points)
				}
			}
		}
		v.Rows = append(v.Rows, row)
	}
	// Multiple surfaces read the same immutable measurements. Append only
	// when an input changed, and never draw a jump across a membership change.
	changed := false
	for i := range v.Rows {
		row := &v.Rows[i]
		p := row.Latest()
		if p == nil {
			continue
		}
		stamp := sourceStamp{row.ID, p.AtMS}
		if v.Online == len(m.members) {
			m.members = append(m.members, stamp)
			m.total = nil
		} else if m.members[v.Online] != stamp {
			if m.members[v.Online].id != stamp.id {
				m.total = nil
			}
			m.members[v.Online] = stamp
			changed = true
		}
		v.Online++
	}
	if len(m.members) != v.Online {
		m.members = m.members[:v.Online]
		m.total = nil
	}
	if (m.subscribedLocked() || m.idle != nil) && v.Online > 0 {
		if changed || len(m.total) == 0 {
			total := combine(v.Rows)
			total.AtMS = now.UnixMilli()
			total.Refresh = m.refresh
			m.total = appendPoint(m.total, total)
		}
		v.Total.Recent = slices.Clip(m.total)
	}
	return v
}
