//go:build !android && !ios

package remote

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/host"
)

// Read hardware once, off the UI thread. Fastfetch can enrich the platform
// readings without loading a user's presets or running custom command modules.
func DesktopInfo(ctx context.Context) DeviceInfo {
	v := DeviceInfo{Arch: runtime.GOARCH}
	platform, _, version, _ := host.PlatformInformationWithContext(ctx)
	v.System = strings.TrimSpace(platform + " " + version)
	v.Kernel, _ = host.KernelVersionWithContext(ctx)
	if t, err := host.BootTimeWithContext(ctx); err == nil {
		v.BootTime = int64(t)
	}
	if data, err := cpu.InfoWithContext(ctx); err == nil && len(data) > 0 {
		v.CPU = data[0].ModelName
	}
	if sh := os.Getenv("SHELL"); sh != "" {
		v.Shell = filepath.Base(sh)
	}
	platformInfo(ctx, &v)
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	bin, err := exec.LookPath("fastfetch")
	if err != nil {
		bin = ""
	}
	if bin == "" && runtime.GOOS == "darwin" {
		for _, p := range []string{"/opt/homebrew/bin/fastfetch", "/usr/local/bin/fastfetch"} {
			if _, err := os.Stat(p); err == nil {
				bin = p
				break
			}
		}
	}
	if bin != "" {
		cmd := exec.CommandContext(ctx, bin, "--config", "none", "--format", "json", "--structure", "OS:Host:Kernel:CPU:GPU:Display:DE:WM:Packages:Locale")
		if data, err := cmd.Output(); err == nil {
			v.addFastfetch(data)
		}
	}
	return v
}

func (v *DeviceInfo) addFastfetch(data []byte) {
	var modules []struct {
		Type   string
		Result json.RawMessage
	}
	if json.Unmarshal(data, &modules) != nil {
		return
	}
	set := func(dst *string, s string) {
		s = strings.Join(strings.Fields(s), " ")
		if s != "" && len(s) <= 256 {
			*dst = s
		}
	}
	var desktops []string
	for _, m := range modules {
		switch m.Type {
		case "OS", "Host", "Kernel", "CPU", "WM", "DE":
			var r struct{ Name, PrettyName, Version, Release, Architecture, CPU, ProtocolName string }
			if json.Unmarshal(m.Result, &r) != nil {
				continue
			}
			switch m.Type {
			case "OS":
				set(&v.System, r.PrettyName)
			case "Host":
				set(&v.Model, r.Name)
			case "Kernel":
				set(&v.Kernel, r.Name+" "+r.Release)
				set(&v.Arch, r.Architecture)
			case "CPU":
				set(&v.CPU, r.CPU)
			case "DE", "WM":
				if r.PrettyName != "" {
					desc := strings.TrimSpace(r.PrettyName + " " + r.Version)
					if r.ProtocolName != "" {
						desc += " (" + r.ProtocolName + ")"
					}
					desktops = append(desktops, desc)
				}
			}
		case "GPU":
			var cards []struct{ Name string }
			if json.Unmarshal(m.Result, &cards) != nil {
				continue
			}
			var names []string
			for _, card := range cards {
				if card.Name != "" {
					names = append(names, card.Name)
				}
			}
			set(&v.GPU, strings.Join(names, " · "))
		case "Display":
			var screens []struct {
				Output struct {
					Width, Height int
					RefreshRate   float64
				}
			}
			if json.Unmarshal(m.Result, &screens) != nil {
				continue
			}
			var labels []string
			for _, screen := range screens {
				d := screen.Output
				if d.Width <= 0 || d.Height <= 0 {
					continue
				}
				label := fmt.Sprintf("%d × %d", d.Width, d.Height)
				if d.RefreshRate > 0 {
					label += fmt.Sprintf(" · %.0f Hz", d.RefreshRate)
				}
				labels = append(labels, label)
			}
			set(&v.Display, strings.Join(labels, " / "))
		case "Packages":
			var counts map[string]int
			if json.Unmarshal(m.Result, &counts) != nil {
				continue
			}
			var labels []string
			for name, n := range counts {
				if name != "all" && n > 0 {
					labels = append(labels, name+" "+strconv.Itoa(n))
				}
			}
			slices.Sort(labels)
			set(&v.Packages, strings.Join(labels, " · "))
		case "Locale":
			var name string
			if json.Unmarshal(m.Result, &name) == nil && name != "C.UTF-8" && name != "C" {
				set(&v.Locale, name)
			}
		}
	}
	set(&v.Desktop, strings.Join(slices.Compact(desktops), " · "))
}
