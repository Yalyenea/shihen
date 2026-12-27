package remote

import (
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"shihen/internal/domain"
)

// DeviceInfo is the complete set of descriptive fields allowed on the wire.
// Keep host IDs, usernames, paths, interface addresses and Wi-Fi names out.
type DeviceInfo struct {
	System       string   `json:",omitempty"`
	Model        string   `json:",omitempty"`
	Kernel       string   `json:",omitempty"`
	Arch         string   `json:",omitempty"`
	CPU          string   `json:",omitempty"`
	CPUFrequency string   `json:",omitempty"`
	GPU          string   `json:",omitempty"`
	Display      string   `json:",omitempty"`
	Desktop      string   `json:",omitempty"`
	Shell        string   `json:",omitempty"`
	Packages     string   `json:",omitempty"`
	Locale       string   `json:",omitempty"`
	BootTime     int64    `json:",omitempty"`
	Network      string   `json:",omitempty"`
	Battery      *float64 `json:",omitempty"`
	BatteryTemp  *float64 `json:",omitempty"`
	CPUTemp      float64  `json:",omitempty"`
	MemoryTemp   float64  `json:",omitempty"`
	GPUTemp      float64  `json:",omitempty"`
	Charging     *bool    `json:",omitempty"`
}

const maxInfoBytes = 256

func (i *DeviceInfo) textFields() []*string {
	return []*string{&i.System, &i.Model, &i.Kernel, &i.Arch, &i.CPU, &i.CPUFrequency, &i.GPU, &i.Display, &i.Desktop, &i.Shell, &i.Packages, &i.Locale, &i.Network}
}

// Constrain hardware labels at the source. A long driver string must not
// invalidate the entire resource sample. Keep wire validation strict.
func (i *DeviceInfo) cleanLabels() {
	for _, field := range i.textFields() {
		s := strings.ToValidUTF8(*field, "")
		if strings.IndexFunc(s, unicode.IsControl) >= 0 {
			s = strings.Join(strings.FieldsFunc(s, unicode.IsControl), " ")
		}
		if len(s) > maxInfoBytes {
			end := maxInfoBytes
			for end > 0 && !utf8.RuneStart(s[end]) {
				end--
			}
			s = s[:end]
		}
		*field = strings.TrimSpace(s)
	}
}

func (i DeviceInfo) valid() bool {
	for _, v := range i.textFields() {
		if len(*v) > maxInfoBytes || strings.IndexFunc(*v, unicode.IsControl) >= 0 {
			return false
		}
	}
	return i.BootTime >= 0 && i.BootTime < 1<<35 &&
		i.CPUTemp >= 0 && i.CPUTemp < 130 && i.MemoryTemp >= 0 && i.MemoryTemp < 130 && i.GPUTemp >= 0 && i.GPUTemp < 130 &&
		(i.Battery == nil || *i.Battery >= 0 && *i.Battery <= 100) &&
		(i.BatteryTemp == nil || *i.BatteryTemp >= -80 && *i.BatteryTemp <= 150)
}

func (m *Monitor) SetInfo(info DeviceInfo) {
	info.cleanLabels()
	m.mu.Lock()
	defer m.mu.Unlock()
	m.info = info
	m.notify()
}

// A menu and a window may be watching the same peer concurrently.
func (m *Monitor) RequestTemperatures() func() {
	m.temperatureViews.Add(1)
	return sync.OnceFunc(func() { m.temperatureViews.Add(-1) })
}

type temperatureSource struct {
	mu    sync.Mutex
	read  func(domain.ResourceMask) domain.Temperatures
	last  time.Time
	off   domain.ResourceMask
	value domain.Temperatures
	busy  bool
}

func (m *Monitor) SetTemperatureReader(read func(domain.ResourceMask) domain.Temperatures) {
	s := &m.sensors
	s.mu.Lock()
	defer s.mu.Unlock()
	s.last = time.Time{}
	s.read = read
}

// Share a live sensor read across local and remote previews. Slow platform
// calls must not hold the monitor lock or run on the UI thread.
func (m *Monitor) Temperatures(off domain.ResourceMask) domain.Temperatures {
	const parts = domain.CPU | domain.Memory | domain.GPU
	if off&domain.Thermal != 0 || parts&^off == 0 {
		return domain.Temperatures{}
	}
	off &= parts
	s := &m.sensors
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.read == nil {
		return domain.Temperatures{}
	}
	age := time.Since(s.last)
	interval := 5 * time.Second
	if s.value == (domain.Temperatures{}) {
		interval = time.Minute
	}
	if !s.busy && (s.off != off || age >= interval) {
		s.busy = true
		read := s.read
		go func() {
			t := read(off)
			s.mu.Lock()
			changed := t != s.value || off != s.off
			s.value, s.off, s.last, s.busy = t, off, time.Now(), false
			s.mu.Unlock()
			if changed {
				m.notify()
			}
		}()
	}
	if s.off != off || age > 15*time.Second {
		return domain.Temperatures{}
	}
	t := s.value
	if off&domain.CPU != 0 {
		t.CPU = 0
	}
	if off&domain.Memory != 0 {
		t.Memory, t.MemorySensor = 0, ""
	}
	if off&domain.GPU != 0 {
		t.GPU = 0
	}
	return t
}

func (v *DeviceInfo) SetTemperatures(t domain.Temperatures) {
	v.CPUTemp, v.MemoryTemp, v.GPUTemp = t.CPU, t.Memory, t.GPU
}

func (m *Monitor) infoForShare(off domain.ResourceMask, temperatures bool) DeviceInfo {
	m.mu.Lock()
	v := m.info
	m.mu.Unlock()
	v.CPUTemp, v.MemoryTemp, v.GPUTemp = 0, 0, 0
	if temperatures {
		v.SetTemperatures(m.Temperatures(off))
	}
	if off&domain.CPU != 0 {
		v.CPU = ""
		v.CPUFrequency = ""
	}
	if off&domain.GPU != 0 {
		v.GPU = ""
	}
	if off&domain.Network != 0 {
		v.Network = ""
	}
	if off&domain.Power != 0 {
		v.Battery = nil
		v.Charging = nil
	}
	if !temperatures || off&(domain.Thermal|domain.Power) != 0 {
		v.BatteryTemp = nil
	}
	return v
}
