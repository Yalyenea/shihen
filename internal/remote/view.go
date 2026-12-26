package remote

import (
	"runtime"
	"slices"
	"time"

	"shihen/internal/domain"
)

const (
	LocalID    = "local"
	TotalID    = "total"
	OverviewID = "overview"
)

type sourceStamp struct {
	id string
	at int64
}

type Row struct {
	Device
	OS     string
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
	Rows    []Row
	Total   Row
	Online  int
	Share   string
	Sharing bool
	Err     error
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

func (m *Monitor) View(now time.Time, snap *domain.Snapshot) View {
	m.mu.Lock()
	defer m.mu.Unlock()
	v := View{Rows: make([]Row, 0, len(m.cfg.Devices)+1), Share: m.cfg.Share, Sharing: m.server != nil, Err: m.loadErr}
	if v.Err == nil {
		v.Err = m.shareErr
	}
	v.Total.ID = TotalID
	local := Row{Device: Device{ID: LocalID}, OS: runtime.GOOS}
	if snap != nil {
		local.Recent = snap.Recent
	}
	if p := local.Latest(); p != nil {
		local.LastMS = p.AtMS
		if age := now.UnixMilli() - p.AtMS; age < -5000 || age > p.Refresh.MaxGap().Milliseconds() {
			local.Recent = nil
		}
	}
	v.Rows = append(v.Rows, local)
	seen := map[string]int{}
	for _, d := range m.cfg.Devices {
		row := Row{Device: d}
		if c := m.active[d.ID]; c != nil {
			row.OS, row.Err = c.os, c.err
			if n := len(c.points); n > 0 {
				last := c.points[n-1]
				row.LastMS = last.AtMS
				age := now.UnixMilli() - last.AtMS
				switch {
				case row.Err != nil:
				case age < -5000 || age > max(8000, last.Refresh.MaxGap().Milliseconds()):
					row.Err = ErrTimeout
				default:
					row.Recent = slices.Clip(c.points)
					// Opening a second surface must not displace a live pin
					// when another address reaches the same machine.
					if c.boot != "" {
						prev, duplicate := seen[c.boot]
						if duplicate && d.ID != m.pinned {
							row.Err, row.Recent = ErrDuplicate, nil
						} else {
							if duplicate {
								v.Rows[prev].Err, v.Rows[prev].Recent = ErrDuplicate, nil
							}
							seen[c.boot] = len(v.Rows)
						}
					}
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
	if (m.allLocked() || m.idle != nil) && v.Online > 0 {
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
