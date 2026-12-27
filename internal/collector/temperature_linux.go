package collector

import (
	"path/filepath"
	"strconv"

	"shihen/internal/domain"
	"shihen/internal/sensors"
)

func Temperatures(off domain.ResourceMask) domain.Temperatures {
	return hwmonTemperatures("/sys/class/hwmon", off)
}

func hwmonTemperatures(root string, off domain.ResourceMask) (t domain.Temperatures) {
	dirs, _ := filepath.Glob(filepath.Join(root, "hwmon*"))
	for _, dir := range dirs {
		var kind domain.ResourceMask
		switch sensors.HWMon[sysText(filepath.Join(dir, "name"))] {
		case "Memory":
			kind = domain.Memory
		case "CPU":
			kind = domain.CPU
		case "GPU":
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
