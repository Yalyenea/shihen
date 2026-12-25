package diskinfo

import (
	"context"
	"os/exec"
	"strings"

	"howett.net/plist"
)

func readHealth(ctx context.Context) Health {
	data, err := exec.CommandContext(ctx, "/usr/sbin/diskutil", "info", "-plist", "/").Output()
	if err != nil {
		return Health{}
	}
	var d struct {
		VolumeName, FilesystemName, BusProtocol, SMARTStatus string
		SolidState                                           bool
		SMARTDeviceSpecificKeysMayVaryNotGuaranteed          map[string]int64
	}
	if _, err := plist.Unmarshal(data, &d); err != nil {
		return Health{}
	}
	labels := []string{d.VolumeName, d.FilesystemName, d.BusProtocol}
	if d.SolidState {
		labels = append(labels, "SSD")
	}
	h := Health{Device: strings.Trim(strings.Join(labels, " · "), " ·")}
	switch d.SMARTStatus {
	case "Verified":
		h.Passed = new(true)
	case "Failing":
		h.Passed = new(false)
	}
	get := func(key string) *int64 {
		v, ok := d.SMARTDeviceSpecificKeysMayVaryNotGuaranteed[key]
		if !ok || v < 0 {
			return nil
		}
		return &v
	}
	if k := get("TEMPERATURE"); k != nil && *k > 0 && *k < 65535 {
		h.Celsius = new(*k - 273)
	}
	h.Wear, h.Spare = get("PERCENTAGE_USED"), get("AVAILABLE_SPARE")
	h.Hours, h.MediaErrors = get("POWER_ON_HOURS_0"), get("MEDIA_ERRORS_0")
	h.Written = writtenBytes(get("DATA_UNITS_WRITTEN_0"))
	return h
}
