package phone

import "context"

// Sensor keeps the foreground metrics and the on-demand, private usage report separate.
//
//mygo:native
type Sensor interface {
	Sample(ctx context.Context) (string, error)
	Usage(ctx context.Context) (string, error)
	OpenUsageSettings(ctx context.Context) error
}
