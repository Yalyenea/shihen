package collector

import "shihen/internal/domain"

// A peak is comparable across systems with one package sensor or several
// core sensors. Reject disconnected sensors and driver sentinels.
func recordTemperature(t *domain.Temperatures, kind, off domain.ResourceMask, c float64) {
	if off&(kind|domain.Thermal) != 0 || !(c > 0 && c < 130) {
		return
	}
	switch kind {
	case domain.CPU:
		t.CPU = max(t.CPU, c)
	case domain.Memory:
		t.Memory = max(t.Memory, c)
	case domain.GPU:
		t.GPU = max(t.GPU, c)
	}
}
