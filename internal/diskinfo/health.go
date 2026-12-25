// Package diskinfo provides on-demand storage diagnostics outside the live sampler.
package diskinfo

import (
	"context"
	"time"
)

// Health describes the system drive. Missing counters are distinct from zero.
type Health struct {
	Device                                            string
	Passed                                            *bool
	Celsius, Wear, Spare, Hours, Written, MediaErrors *int64
}

func ReadHealth(ctx context.Context) Health {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	return readHealth(ctx)
}

// NVMe data units are thousands of 512-byte sectors.
func writtenBytes(units *int64) *int64 {
	if units == nil || *units <= 0 || *units > (1<<63-1)/512000 {
		return nil
	}
	return new(*units * 512000)
}
