package remote

import (
	"context"
	"slices"

	"shihen/internal/domain"
)

type NetworkDetails struct {
	Addresses    []Address
	Gateway, DNS string
}

type phoneState struct {
	points  []domain.SystemPoint
	network NetworkDetails
}

// NewPhone restores an enabled share only when the app enters the foreground.
func NewPhone(ctx context.Context, path string, vault Vault) *Monitor {
	m := newMonitor(ctx, path, vault, nil, &phoneState{})
	m.latest = m.phoneSample
	return m
}

func (m *Monitor) phoneSample() (domain.SystemPoint, domain.ResourceMask) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.phone.points) == 0 {
		return domain.SystemPoint{}, domain.SystemMetrics
	}
	return m.phone.points[len(m.phone.points)-1], 0
}

func (m *Monitor) Addresses() []Address {
	if m.phone == nil {
		return Addresses()
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return shareAddresses(m.phone.network.Addresses)
}

func (m *Monitor) PhoneNetwork() NetworkDetails {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := m.phone.network
	n.Addresses = slices.Clone(n.Addresses)
	return n
}

func (m *Monitor) UpdatePhone(point domain.SystemPoint, info DeviceInfo, network NetworkDetails) {
	info.cleanLabels()
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.paused {
		return
	}
	m.info = info
	m.phone.points = appendPoint(m.phone.points, point)
	m.phone.network = network
	// The sampler is the phone UI's clock. No timers survive suspension.
	m.notify()
}
