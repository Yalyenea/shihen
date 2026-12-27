// Package phone collects a foreground-only snapshot through Android's public APIs.
package phone

import (
	"context"
	"encoding/json"
	"log"
	"time"

	"shihen/internal/domain"
	"shihen/internal/remote"

	"github.com/egoist/mygo"
)

func New(ctx context.Context, path string, vault remote.Vault, sensor Sensor) *remote.Monitor {
	if sensor == nil {
		viewer := remote.New(ctx, path, vault, nil)
		mygo.Power.OnSuspend(func() { viewer.Pause(true) })
		mygo.Power.OnResume(func() { viewer.Pause(false) })
		return viewer
	}
	m := remote.NewPhone(ctx, path, vault)
	var stop context.CancelFunc
	resume := func() {
		if stop != nil {
			return
		}
		var active context.Context
		active, stop = context.WithCancel(ctx)
		m.Pause(false)
		go collect(active, m, sensor)
	}
	mygo.Power.OnSuspend(func() {
		m.Pause(true)
		if stop != nil {
			stop()
			stop = nil
		}
	})
	mygo.Power.OnResume(resume)
	resume()
	return m
}

type reading struct {
	Info                                   remote.DeviceInfo
	Cores                                  int
	MemUsed, MemTotal, DiskUsed, DiskTotal int64
	Rx, Tx                                 int64
	Network                                remote.NetworkDetails
	at                                     time.Time
}

func (r reading) point(prev reading) domain.SystemPoint {
	const refresh domain.RefreshSeconds = 2
	p := domain.SystemPoint{AtMS: r.at.UnixMilli(), Refresh: refresh, CPUCores: r.Cores,
		MemUsed: &r.MemUsed, MemTotal: &r.MemTotal, DiskUsed: &r.DiskUsed, DiskTotal: &r.DiskTotal}
	span := r.at.Sub(prev.at)
	rate := func(total, last int64) *float64 {
		if last < 0 || total < last || span <= 0 || span > refresh.MaxGap() {
			return nil
		}
		return new(float64(total-last) / span.Seconds())
	}
	p.RxBPS, p.TxBPS = rate(r.Rx, prev.Rx), rate(r.Tx, prev.Tx)
	return p
}

func read[T any](ctx context.Context, query func(context.Context) (string, error)) (T, error) {
	var result T
	data, err := query(ctx)
	if err == nil {
		err = json.Unmarshal([]byte(data), &result)
	}
	return result, err
}

func Usage(ctx context.Context, sensor Sensor) (domain.AppUsageWeek, error) {
	return read[domain.AppUsageWeek](ctx, sensor.Usage)
}

func collect(ctx context.Context, m *remote.Monitor, sensor Sensor) {
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	var prev reading
	for ctx.Err() == nil {
		r, err := read[reading](ctx, sensor.Sample)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			log.Printf("phone metrics: %v", err)
		} else {
			r.at = time.Now()
			m.UpdatePhone(r.point(prev), r.Info, r.Network)
			prev = r
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
