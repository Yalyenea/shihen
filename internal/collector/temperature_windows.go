package collector

import (
	"strings"

	"shihen/internal/domain"

	"github.com/yusufpapurcu/wmi"
)

// ACPI thermal zones do not identify the component. Use labelled
// sensors exposed by a running LibreHardwareMonitor instance.
func Temperatures(off domain.ResourceMask) (t domain.Temperatures) {
	var rows []struct {
		Name, Identifier string
		Value            float32
	}
	if wmi.QueryNamespace("SELECT Name, Identifier, Value FROM Sensor WHERE SensorType='Temperature'", &rows, `root\LibreHardwareMonitor`) != nil {
		return
	}
	for _, row := range rows {
		id := strings.ToLower(row.Identifier)
		switch {
		case strings.HasPrefix(id, "/intelcpu/"), strings.HasPrefix(id, "/amdcpu/"):
			recordTemperature(&t, domain.CPU, off, float64(row.Value))
		case strings.HasPrefix(id, "/dimm/"), strings.HasPrefix(id, "/ram/"):
			recordTemperature(&t, domain.Memory, off, float64(row.Value))
		case strings.Contains(id, "gpu/") && (row.Name == "GPU Core" || row.Name == "GPU Hot Spot"):
			recordTemperature(&t, domain.GPU, off, float64(row.Value))
		}
	}
	return
}
