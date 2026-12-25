package collector

import (
	"math"
	"testing"

	"shihen/internal/domain"
)

func TestComponentTemperatures(t *testing.T) {
	var v domain.Temperatures
	for _, c := range []float64{-5, 62, 60, math.NaN(), 255} {
		recordTemperature(&v, domain.CPU, 0, c)
	}
	recordTemperature(&v, domain.GPU, domain.GPU, 55)
	recordTemperature(&v, domain.CPU, domain.Thermal, 76)
	if v.CPU != 62 || v.GPU != 0 {
		t.Fatal(v)
	}
}
