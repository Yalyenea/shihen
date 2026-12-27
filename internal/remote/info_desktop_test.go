//go:build !android && !ios

package remote

import (
	"bytes"
	"encoding/json"
	"testing"

	"shihen/internal/domain"
)

func TestDeviceInfoScope(t *testing.T) {
	var info DeviceInfo
	info.addFastfetch([]byte(`[
		{"type":"OS","result":{"prettyName":"Omarchy"}},
		{"type":"Host","result":{"name":"Workstation","uuid":"private","serial":"private"}},
		{"type":"Kernel","result":{"name":"Linux","release":"7.3","architecture":"x86_64"}},
		{"type":"CPU","result":{"cpu":"Ryzen 7"}},
		{"type":"GPU","result":[{"name":"T600"},{"name":"Radeon"}]},
		{"type":"Display","result":[{"serial":"private","output":{"width":1920,"height":1080,"refreshRate":74.97}}]},
		{"type":"Packages","result":{"all":42,"pacman":40,"flatpak":2}},
		{"type":"LocalIp","result":{"name":"private"}}
	]`))
	if !info.valid() || info.Model != "Workstation" || info.System != "Omarchy" || info.Arch != "x86_64" || info.GPU != "T600 · Radeon" || info.Display != "1920 × 1080 · 75 Hz" || info.Packages != "flatpak 2 · pacman 40" {
		t.Fatal(info)
	}
	info.Battery = new(42.)
	info.BatteryTemp = new(26.)
	info.Network = "Wi-Fi"
	m := &Monitor{info: info}
	data, err := json.Marshal(m.infoForShare(domain.CPU|domain.Network|domain.Power|domain.Thermal, true))
	if err != nil || bytes.Contains(data, []byte("private")) || bytes.Contains(data, []byte("Ryzen")) || bytes.Contains(data, []byte("Wi-Fi")) || bytes.Contains(data, []byte("Battery")) {
		t.Fatalf("unexpected device profile %s, %v", data, err)
	}
}
