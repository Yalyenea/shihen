package domain

import "math"

// Each metric has its own denominator. A missing GPU reading, for example,
// should not count as a zero or reduce the number of valid CPU observations.
type SystemValue struct {
	Sum   float64
	Count int64
}

func sample[T int64 | float64](v *T) SystemValue {
	if v == nil {
		return SystemValue{}
	}
	return SystemValue{Sum: float64(*v), Count: 1}
}

func (s SystemValue) mean() *float64 {
	if s.Count == 0 {
		return nil
	}
	return new(s.Sum / float64(s.Count))
}

func (s SystemValue) bytes() *int64 {
	if s.Count == 0 {
		return nil
	}
	return new(int64(math.Round(s.Sum / float64(s.Count))))
}

type SystemSummary struct {
	AtMS                                   int64
	CPU, GPU, GPUMem, Load1                SystemValue
	MemUsed, MemTotal, SwapUsed, SwapTotal SystemValue
	DiskUsed, DiskTotal, ReadBPS, WriteBPS SystemValue
	RxBPS, TxBPS, Battery                  SystemValue
	PeakCPU                                *float64
	PeakMemory                             *int64
	Charging, OnAC                         *bool
	Thermal                                *string
}

func (s *SystemSummary) Values() [15]*SystemValue {
	return [15]*SystemValue{
		&s.CPU, &s.GPU, &s.GPUMem, &s.Load1,
		&s.MemUsed, &s.MemTotal, &s.SwapUsed, &s.SwapTotal,
		&s.DiskUsed, &s.DiskTotal, &s.ReadBPS, &s.WriteBPS,
		&s.RxBPS, &s.TxBPS, &s.Battery,
	}
}

func (p SystemPoint) Summary() SystemSummary {
	if p.Samples != nil {
		return *p.Samples
	}
	return SystemSummary{
		AtMS: p.AtMS, CPU: sample(p.CPUPct), GPU: sample(p.GPUPct), GPUMem: sample(p.GPUMemUsed), Load1: sample(p.Load1),
		MemUsed: sample(p.MemUsed), MemTotal: sample(p.MemTotal), SwapUsed: sample(p.SwapUsed), SwapTotal: sample(p.SwapTotal),
		DiskUsed: sample(p.DiskUsed), DiskTotal: sample(p.DiskTotal), ReadBPS: sample(p.ReadBPS), WriteBPS: sample(p.WriteBPS),
		RxBPS: sample(p.RxBPS), TxBPS: sample(p.TxBPS), Battery: sample(p.BatteryPct),
		PeakCPU: p.CPUPct, PeakMemory: p.MemUsed, Charging: p.Charging, OnAC: p.OnAC, Thermal: p.Thermal,
	}
}

func (s *SystemSummary) Add(p SystemPoint) {
	v := p.Summary()
	fields := s.Values()
	for i, part := range v.Values() {
		fields[i].Sum += part.Sum
		fields[i].Count += part.Count
	}
	if v.PeakCPU != nil && (s.PeakCPU == nil || *v.PeakCPU > *s.PeakCPU) {
		s.PeakCPU = v.PeakCPU
	}
	if v.PeakMemory != nil && (s.PeakMemory == nil || *v.PeakMemory > *s.PeakMemory) {
		s.PeakMemory = v.PeakMemory
	}
	if v.AtMS >= s.AtMS {
		s.AtMS = v.AtMS
		if v.Charging != nil {
			s.Charging = v.Charging
		}
		if v.OnAC != nil {
			s.OnAC = v.OnAC
		}
		if v.Thermal != nil {
			s.Thermal = v.Thermal
		}
	}
}

func (s SystemSummary) Point() *SystemPoint {
	return &SystemPoint{
		AtMS: s.AtMS, Samples: &s,
		CPUPct: s.CPU.mean(), GPUPct: s.GPU.mean(), GPUMemUsed: s.GPUMem.bytes(), Load1: s.Load1.mean(),
		MemUsed: s.MemUsed.bytes(), MemTotal: s.MemTotal.bytes(), SwapUsed: s.SwapUsed.bytes(), SwapTotal: s.SwapTotal.bytes(),
		DiskUsed: s.DiskUsed.bytes(), DiskTotal: s.DiskTotal.bytes(), ReadBPS: s.ReadBPS.mean(), WriteBPS: s.WriteBPS.mean(),
		RxBPS: s.RxBPS.mean(), TxBPS: s.TxBPS.mean(), BatteryPct: s.Battery.mean(),
		PeakCPU: s.PeakCPU, PeakMemory: s.PeakMemory, Charging: s.Charging, OnAC: s.OnAC, Thermal: s.Thermal,
	}
}

// Temperatures are live-only component readings in °C. Zero means unavailable.
type Temperatures struct {
	CPU, GPU, Memory float64
	MemorySensor     string
}
