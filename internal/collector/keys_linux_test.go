//go:build linux && !android

package collector

import (
	"context"
	"os"
	"testing"
	"time"

	"shihen/internal/domain"
)

func TestHyprCountLifecycle(t *testing.T) {
	locked, reply := "false", "30:2,302:1"
	var starts, stops int
	k := hyprCounter{request: func(ctx context.Context, cmd string) (string, error) {
		switch cmd {
		case "/locked":
			return locked, nil
		case hyprCountStart:
			starts++
			return "0", nil
		case hyprCountRead:
			return reply, nil
		case hyprCountStop:
			stops++
			return "57:2", nil
		default:
			t.Fatalf("unexpected command %q", cmd)
			return "", nil
		}
	}}
	var count, observed int64
	emit := func(e domain.Event) error {
		if e.Keys == nil {
			t.Fatal("missing aggregate")
		}
		if count == 0 && (e.Keys.Counts.Alpha != 2 || e.Keys.KeyCodes[0] != 2 || e.Keys.Combos["Ctrl+C"] != 1) {
			t.Fatal("incorrect histogram")
		}
		count += e.Keys.Counts.Total()
		observed += e.Keys.ObservedMS
		return nil
	}
	now := time.Unix(120, 0)
	sample := func() {
		t.Helper()
		if state, err := k.sample(t.Context(), now, emit); state != domain.Active || err != nil {
			t.Fatalf("state=%s err=%v", state, err)
		}
		now = now.Add(time.Second)
	}
	sample()
	sample()
	locked = "true"
	sample()
	sample()
	if k.active || starts != 1 || stops != 1 || count != 3 || observed != 1000 {
		t.Fatalf("lock did not pause: starts=%d stops=%d count=%d observed=%d", starts, stops, count, observed)
	}
	locked = "false"
	sample()
	reply = "expired"
	sample()
	if !k.active || starts != 3 {
		t.Fatal("configuration reload did not reattach")
	}
	if err := k.finish(now, emit); err != nil {
		t.Fatal(err)
	}
	if k.active || stops != 2 || count != 5 || observed != 2000 {
		t.Fatalf("shutdown did not drain: stops=%d count=%d observed=%d", stops, count, observed)
	}
}

func TestHyprCountIgnoresCancelDuringPoll(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	k := hyprCounter{active: true, request: func(_ context.Context, _ string) (string, error) {
		cancel()
		return "", context.Canceled
	}}
	if state, err := k.sample(ctx, time.Now(), nil); state != "" || err != nil || !k.active {
		t.Fatal("cancellation must leave the final drain to finish")
	}
}

func TestHyprCountRejectsUnknownLockState(t *testing.T) {
	for _, tc := range []struct {
		locked string
		err    error
		state  domain.State
	}{
		{"unknown request", nil, domain.Unsupported},
		{"", os.ErrPermission, domain.NeedsPermission},
		{"", os.ErrDeadlineExceeded, domain.Error},
	} {
		k := hyprCounter{request: func(_ context.Context, cmd string) (string, error) {
			if cmd != "/locked" {
				t.Fatalf("unexpected command %q", cmd)
			}
			return tc.locked, tc.err
		}}
		if state, err := k.sample(t.Context(), time.Now(), nil); state != tc.state || err != nil || k.active {
			t.Fatalf("state=%s err=%v active=%v", state, err, k.active)
		}
	}
}
