package domain

// LoadEvent describes one sustained episode. Peak and AppValue are percentages
// for CPU/GPU. For memory events AppValue is bytes and Peak is either the OS
// pressure level (1 elevated, 2 critical) or Linux's PSI "some" percentage.
type LoadEvent struct {
	StartMS, EndMS, PeakMS int64
	Kind                   string
	Peak                   float64
	AppName                string
	AppValue               float64
}

const (
	LoadCPU      = "cpu"
	LoadGPU      = "gpu"
	LoadPressure = "pressure"
	LoadStall    = "stall"
)

func (e LoadEvent) Metric() ResourceMask {
	switch e.Kind {
	case LoadCPU:
		return CPU
	case LoadGPU:
		return GPU
	default:
		return Memory
	}
}
