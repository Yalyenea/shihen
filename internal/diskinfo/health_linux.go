package diskinfo

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"
)

// Follow partitions and single-device mappings only. A RAID set cannot
// truthfully be represented by one member's SMART status.
func rootDevice() string {
	var st unix.Stat_t
	if unix.Stat("/", &st) != nil {
		return ""
	}
	path, err := filepath.EvalSymlinks(fmt.Sprintf("/sys/dev/block/%d:%d", unix.Major(st.Dev), unix.Minor(st.Dev)))
	for err == nil {
		if _, e := os.Stat(filepath.Join(path, "partition")); e == nil {
			path = filepath.Dir(path)
		}
		slaves, e := os.ReadDir(filepath.Join(path, "slaves"))
		if e != nil || len(slaves) > 1 {
			break
		}
		if len(slaves) == 0 {
			return filepath.Base(path)
		}
		path, err = filepath.EvalSymlinks(filepath.Join(path, "slaves", slaves[0].Name()))
	}
	return ""
}

func readHealth(ctx context.Context) Health {
	dev := rootDevice()
	if dev == "" {
		return Health{}
	}
	model, _ := os.ReadFile(filepath.Join("/sys/block", dev, "device/model"))
	h := Health{Device: strings.TrimSpace(string(model) + " " + dev)}
	// A failing SMART check can return valid JSON and a non-zero exit status.
	data, _ := exec.CommandContext(ctx, "smartctl", "-n", "standby", "-j", "-H", "-A", "/dev/"+dev).Output()
	var d struct {
		Status      struct{ Passed *bool } `json:"smart_status"`
		Temperature struct{ Current *int64 }
		Power       struct{ Hours *int64 } `json:"power_on_time"`
		NVMe        struct {
			Used    *int64 `json:"percentage_used"`
			Spare   *int64 `json:"available_spare"`
			Written *int64 `json:"data_units_written"`
			Errors  *int64 `json:"media_errors"`
		} `json:"nvme_smart_health_information_log"`
	}
	if json.Unmarshal(data, &d) == nil {
		h.Passed, h.Celsius, h.Hours = d.Status.Passed, d.Temperature.Current, d.Power.Hours
		h.Wear, h.Spare, h.MediaErrors = d.NVMe.Used, d.NVMe.Spare, d.NVMe.Errors
		h.Written = writtenBytes(d.NVMe.Written)
	}
	return h
}
