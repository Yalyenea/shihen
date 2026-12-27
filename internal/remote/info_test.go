package remote

import (
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
	"unicode/utf8"

	"shihen/internal/domain"
)

func TestHardwareLabelsStayWithinWireLimit(t *testing.T) {
	label := "X\n\x00" + strings.Repeat("显卡", 70)
	info := DeviceInfo{CPU: "a\tb", GPU: label}
	if info.valid() {
		t.Fatal("malformed peer accepted")
	}
	m := &Monitor{}
	m.SetInfo(info)
	clean := m.infoForShare(0, false)
	if !clean.valid() || !utf8.ValidString(clean.GPU) || !strings.HasPrefix(clean.GPU, "X 显卡") || clean.CPU != "a b" {
		t.Fatal(clean)
	}
}

func TestTemperatureNotificationAndBackoff(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := &Monitor{changes: make(chan struct{}, 1)}
		reads := 0
		m.SetTemperatureReader(func(domain.ResourceMask) domain.Temperatures {
			reads++
			if reads == 1 {
				return domain.Temperatures{CPU: 43}
			}
			return domain.Temperatures{}
		})
		m.Temperatures(0)
		synctest.Wait()
		if len(m.changes) == 0 || m.Temperatures(0).CPU != 43 {
			t.Fatal("no update after first sensor read")
		}
		for range 3 {
			time.Sleep(6 * time.Second)
			m.Temperatures(0)
			synctest.Wait()
		}
		if reads != 2 {
			t.Fatal("repeatedly queried unavailable sensors", reads)
		}
		time.Sleep(time.Minute)
		m.Temperatures(0)
		synctest.Wait()
		if reads != 3 {
			t.Fatal("did not check for recovered sensors")
		}
	})
}

func TestPreviewTemperatureScope(t *testing.T) {
	m := &Monitor{}
	var reads atomic.Int32
	m.SetTemperatureReader(func(domain.ResourceMask) domain.Temperatures {
		reads.Add(1)
		return domain.Temperatures{CPU: 51, GPU: 47, Memory: 42, MemorySensor: "private"}
	})
	if m.infoForShare(0, false).CPUTemp != 0 || m.infoForShare(domain.Thermal, true).GPUTemp != 0 || reads.Load() != 0 {
		t.Fatal("unrequested sensor read")
	}
	wait := func(off domain.ResourceMask) DeviceInfo {
		deadline := time.Now().Add(time.Second)
		for {
			v := m.infoForShare(off, true)
			if v.CPUTemp != 0 || time.Now().After(deadline) {
				return v
			}
			time.Sleep(time.Millisecond)
		}
	}
	for range 2 {
		v := wait(domain.GPU)
		if !v.valid() || v.CPUTemp != 51 || v.MemoryTemp != 42 || v.GPUTemp != 0 || reads.Load() != 1 {
			t.Fatal(v, reads.Load())
		}
	}
	if v := wait(domain.Memory); v.MemoryTemp != 0 || v.GPUTemp != 47 {
		t.Fatal(v)
	}
}

func TestPhoneSuspendsServing(t *testing.T) {
	m := NewPhone(t.Context(), filepath.Join(t.TempDir(), "devices.json"), testVault{})
	point := domain.SystemPoint{AtMS: time.Now().UnixMilli(), MemTotal: new(int64(12)), MemUsed: new(int64(8))}
	info := DeviceInfo{Model: "Phone", Battery: new(86.), BatteryTemp: new(32.)}
	addrs := []Address{{IP: "100.64.1.2"}, {IP: "127.0.0.1"}, {IP: "100.65.1.3", Tailscale: true}, {IP: "192.168.1.2"}, {IP: "1.1.1.1"}}
	m.Pause(false)
	m.UpdatePhone(point, info, NetworkDetails{Addresses: addrs, Gateway: "192.168.1.1"})
	if m.infoForShare(0, false).BatteryTemp != nil || m.infoForShare(domain.Power, true).BatteryTemp != nil || m.infoForShare(0, true).BatteryTemp == nil {
		t.Fatal("battery temperature escaped its sharing preferences")
	}
	if list := m.Addresses(); len(list) != 3 || !list[0].Tailscale || list[1].Tailscale {
		t.Fatal(list)
	}
	if row := m.View(time.Now(), nil).Rows[0]; row.Latest() == nil || row.Info.Model != "Phone" {
		t.Fatal(row)
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	m.server = &http.Server{Handler: http.NotFoundHandler()}
	m.link = "temporary"
	go m.server.Serve(l)
	m.Pause(true)
	if m.Link() != "" || m.View(time.Now(), nil).Sharing {
		t.Fatal("listener still active")
	}
	m.UpdatePhone(point, info, NetworkDetails{Addresses: addrs})
	if p, _ := m.phoneSample(); p.AtMS != 0 {
		t.Fatal("background sample published")
	}
	m.Pause(false)
	if m.View(time.Now(), nil).Rows[0].Latest() != nil || len(m.Addresses()) > 0 || m.PhoneNetwork().Gateway != "" {
		t.Fatal("old phone reading survived resume")
	}
}
