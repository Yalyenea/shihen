package collector

import (
	"path/filepath"
	"strconv"

	"shihen/internal/domain"
)

func Temperatures(off domain.ResourceMask) domain.Temperatures {
	return hwmonTemperatures("/sys/class/hwmon", off)
}

func hwmonTemperatures(root string, off domain.ResourceMask) (t domain.Temperatures) {
	dirs, _ := filepath.Glob(filepath.Join(root, "hwmon*"))
	for _, dir := range dirs {
		var kind domain.ResourceMask
		switch sysText(filepath.Join(dir, "name")) {
		case "jc42", "spd5118":
			kind = domain.Memory
		case "coretemp", "k10temp", "zenpower", "cpu_thermal", "x86_pkg_temp":
			kind = domain.CPU
		case "amdgpu", "nouveau", "i915", "xe", "nvidia", "gpu_thermal":
			kind = domain.GPU
		default:
			continue
		}
		if off&(kind|domain.Thermal) != 0 {
			continue
		}
		files, _ := filepath.Glob(filepath.Join(dir, "temp*_input"))
		for _, f := range files {
			// Additional GPU inputs may report memory or regulator temperatures.
			if kind == domain.GPU && filepath.Base(f) != "temp1_input" {
				continue
			}
			v, err := strconv.Atoi(sysText(f))
			if err == nil {
				recordTemperature(&t, kind, off, float64(v)/1000)
			}
		}
	}
	return
}
