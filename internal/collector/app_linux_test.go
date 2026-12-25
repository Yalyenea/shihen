//go:build linux && !android

package collector

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"net"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"shihen/internal/domain"
)

func TestWaylandIdleProtocol(t *testing.T) {
	var in, out bytes.Buffer
	global := func(name string, id, version uint32) {
		raw := []byte(name + "\x00")
		data := []uint32{id, uint32(len(raw))}
		for len(raw)%4 != 0 {
			raw = append(raw, 0)
		}
		for len(raw) > 0 {
			data = append(data, binary.NativeEndian.Uint32(raw))
			raw = raw[4:]
		}
		wlSend(&in, 2, 0, append(data, version)...)
	}
	global("wl_seat", 21, 9)
	global("ext_idle_notifier_v1", 42, 2)
	wlSend(&in, 3, 0, 0)
	if !subscribeIdle(struct {
		io.Reader
		io.Writer
	}{&in, &out}) {
		t.Fatal("failed idle subscription")
	}
	for _, want := range []struct {
		id   uint32
		op   uint16
		last uint32
	}{{1, 1, 2}, {1, 0, 3}, {2, 0, 4}, {2, 0, 5}, {5, 2, 4}} {
		obj, op, data, err := wlRead(&out)
		if err != nil || obj != want.id || op != want.op || binary.NativeEndian.Uint32(data[len(data)-4:]) != want.last {
			t.Fatalf("got object %d opcode %d data %x err %v", obj, op, data, err)
		}
	}
}

func TestWaylandIdleTransitions(t *testing.T) {
	client, server := net.Pipe()
	defer server.Close()
	counter := waylandIdle{conn: client, since: new(atomic.Int64)}
	defer counter.close()
	go watchIdle(client, counter.since)
	for _, op := range []uint32{0, 1} {
		if !wlSend(server, 6, op) {
			t.Fatal("send transition")
		}
		// A following display message is consumed after the transition.
		wlSend(server, 1, 1, 3)
		idle := counter.elapsed(t.Context(), time.Now())
		if idle == nil || op == 0 && *idle < 1000 || op == 1 && *idle != 0 {
			t.Fatalf("incorrect idle time for event %d: %v", op, idle)
		}
	}
	t.Setenv("WAYLAND_DISPLAY", "")
	if new(waylandIdle).elapsed(t.Context(), time.Now()) != nil {
		t.Fatal("missing Wayland display must remain unfiltered")
	}
}

func TestHyprLockSkipsForeground(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ctl")
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		buf := make([]byte, len("/locked"))
		if _, err := io.ReadFull(c, buf); err == nil && string(buf) == "/locked" {
			io.WriteString(c, "true")
		}
	}()
	f, err := New(domain.HistorySettings{}).probeWindow(t.Context(), path, false)
	if err != nil || f.AppID != "" || f.IdleMS != nil || f.ObservedAt.IsZero() {
		t.Fatalf("locked sample: %+v err=%v", f, err)
	}
}

func TestLinuxAppsDisabled(t *testing.T) {
	t.Setenv("SWAYSOCK", "/unreachable")
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	err := New(domain.HistorySettings{MonitorOff: domain.ActivityMonitor}).runApp(ctx, nil, func(domain.Event) error {
		t.Fatal("collector attempted to sample with application monitoring disabled")
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
