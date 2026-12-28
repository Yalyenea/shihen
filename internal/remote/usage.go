package remote

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net"
	"net/http"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"shihen/internal/domain"
)

var ErrUsageUnavailable = errors.New("resource details not shared")

// This is also the wire format. Never send paths, command lines, process IDs,
// local database identifiers or account/session information through a share.
type UsageRow struct {
	Name   string
	CPU    *float64 `json:",omitempty"`
	Memory *int64   `json:",omitempty"`
}
type Usage struct {
	Apps   []UsageRow
	Agents []UsageRow
}

const topCount = 10

func (r UsageRow) valid() bool {
	return r.Name != "" && r.Name != "." && r.Name != ".." && validName(r.Name) && !strings.ContainsAny(r.Name, "/\\") &&
		(r.CPU != nil || r.Memory != nil) &&
		(r.CPU == nil || *r.CPU >= 0 && *r.CPU <= 100) &&
		(r.Memory == nil || *r.Memory >= 0 && *r.Memory <= 1<<57)
}

func (u Usage) valid() bool {
	if len(u.Apps) > 2*topCount || len(u.Agents) > 32 {
		return false
	}
	for _, rows := range [][]UsageRow{u.Apps, u.Agents} {
		for _, r := range rows {
			if !r.valid() {
				return false
			}
		}
	}
	return true
}

func (u Usage) Ranked(metric domain.ResourceMask, agents bool) []UsageRow {
	rows := u.Apps
	if agents {
		rows = u.Agents
	}
	out := make([]UsageRow, 0, len(rows))
	for _, v := range rows {
		if metric == domain.CPU && v.CPU != nil || metric == domain.Memory && v.Memory != nil {
			out = append(out, v)
		}
	}
	slices.SortFunc(out, func(a, b UsageRow) int {
		if metric == domain.Memory {
			return cmp.Or(cmp.Compare(*b.Memory, *a.Memory), strings.Compare(a.Name, b.Name))
		}
		return cmp.Or(cmp.Compare(*b.CPU, *a.CPU), strings.Compare(a.Name, b.Name))
	})
	if !agents {
		out = out[:min(len(out), topCount)]
	}
	return out
}

func (u *Usage) limit() {
	// Only the display name crosses a share. Group before ranking so different
	// executable paths (or truncated names) cannot displace or hide a row.
	index := make(map[string]int, len(u.Apps))
	apps := u.Apps[:0]
	for _, r := range u.Apps {
		i, found := index[r.Name]
		if !found {
			index[r.Name] = len(apps)
			apps = append(apps, r)
			continue
		}
		dst := &apps[i]
		if r.CPU != nil && dst.CPU != nil {
			dst.CPU = new(min(100, *dst.CPU+*r.CPU))
		} else if dst.CPU == nil {
			dst.CPU = r.CPU
		}
		if r.Memory != nil && dst.Memory != nil {
			dst.Memory = new(*dst.Memory + *r.Memory)
		} else if dst.Memory == nil {
			dst.Memory = r.Memory
		}
	}
	u.Apps = apps
	cpus := u.Ranked(domain.CPU, false)
	for _, r := range u.Ranked(domain.Memory, false) {
		if !slices.Contains(cpus, r) {
			cpus = append(cpus, r)
		}
	}
	u.Apps = cpus
}

func usageRow(name string, cpu float64, mem int64, off domain.ResourceMask) UsageRow {
	name = filepath.Base(strings.ReplaceAll(name, "\\", "/"))
	name = strings.TrimSpace(strings.ToValidUTF8(name, ""))
	if runes := []rune(name); len(runes) > 60 {
		name = string(runes[:60])
	}
	r := UsageRow{Name: name}
	if off&domain.CPU == 0 && cpu >= 0 {
		r.CPU = new(math.Min(100, cpu))
	}
	if off&domain.Memory == 0 && mem >= 0 {
		r.Memory = new(mem)
	}
	return r
}

func UsageFromSnapshot(s *domain.Snapshot, off domain.ResourceMask) Usage {
	var u Usage
	if s == nil || off&domain.ActivityMonitor != 0 {
		return u
	}
	for _, a := range s.LiveApps {
		r := usageRow(a.Name, a.CPUPct/float64(runtime.NumCPU()), a.MemBytes, a.Omitted|off)
		if r.valid() {
			u.Apps = append(u.Apps, r)
		}
	}
	if off&domain.AIMonitor == 0 {
		for _, a := range s.Agents.Live {
			r := usageRow(a.Agent, a.CPU, a.Memory, a.Omitted|off)
			if len(a.Processes) > 0 && r.valid() {
				u.Agents = append(u.Agents, r)
			}
		}
	}
	u.limit()
	return u
}

type UsageReader func(context.Context) (Usage, error)

func (m *Monitor) SetUsageReader(read UsageReader) {
	m.mu.Lock()
	m.usage = read
	m.mu.Unlock()
}

func (m *Monitor) sharedUsage(ctx context.Context) (Usage, error) {
	m.mu.Lock()
	read, paused := m.usage, m.paused
	m.mu.Unlock()
	if paused {
		return Usage{}, ErrOffline
	}
	if read == nil {
		return Usage{}, ErrUsageUnavailable
	}
	u, err := read(ctx)
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.paused {
		return Usage{}, ErrOffline
	}
	if m.server == nil || !m.sharingUsage {
		return Usage{}, ErrUsageUnavailable
	}
	return u, err
}

// Inspect is scoped to one live connection. Neither the comparison table nor
// the monitor retains these samples. Returning false requests a single reading.
func (m *Monitor) Inspect(parent context.Context, id string, receive func(Usage) bool) error {
	m.mu.Lock()
	c := m.active[id]
	index := slices.IndexFunc(m.cfg.Devices, func(d Device) bool { return d.ID == id && !d.Paused })
	if index < 0 || c == nil || c.err != nil || m.paused || len(c.points) == 0 {
		m.mu.Unlock()
		return ErrOffline
	}
	d, refresh, cores, session, inv := m.cfg.Devices[index], m.refresh, c.points[len(c.points)-1].CPUCores, c.ctx, c.invitation
	m.mu.Unlock()
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	defer context.AfterFunc(session, cancel)()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if !d.Direct {
		return sshUsage(ctx, d.Address, refresh, cores, receive)
	}
	if inv == nil || inv.address != d.Address {
		return ErrPair
	}
	client := inv.client()
	defer client.CloseIdleConnections()
	req, err := http.NewRequestWithContext(ctx, "GET", "https://"+net.JoinHostPort(inv.address, sharePort)+"/v1/usage", nil)
	if err != nil {
		return ErrPair
	}
	req.Header.Set("Authorization", "Bearer "+inv.token)
	tick := time.NewTicker(refresh.Duration())
	defer tick.Stop()
	for {
		res, err := client.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return ErrOffline
		}
		body, err := io.ReadAll(io.LimitReader(res.Body, 32<<10))
		res.Body.Close()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if res.StatusCode == http.StatusForbidden || res.StatusCode == http.StatusNotFound {
			return ErrUsageUnavailable
		}
		if res.StatusCode == http.StatusNoContent {
			return ErrTimeout
		}
		var u Usage
		if err != nil || res.StatusCode != http.StatusOK || len(body) >= 32<<10 || json.Unmarshal(body, &u) != nil || !u.valid() {
			return ErrProbe
		}
		u.limit()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if !receive(u) {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-tick.C:
		}
	}
}
