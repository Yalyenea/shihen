//go:build darwin && !ios

package collector

import (
	"context"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ebitengine/purego"
	"shihen/internal/domain"
)

var tap struct {
	allowed     func() bool
	create      func(uint32, uint32, uint32, uint64, uintptr, uintptr) uintptr
	integer     func(uintptr, uint32) int64
	flags       func(uintptr) uint64
	enable      func(uintptr, bool)
	source      func(uintptr, uintptr, int64) uintptr
	invalidate  func(uintptr)
	loop        func() uintptr
	add, remove func(uintptr, uintptr, uintptr)
	run         func(uintptr, float64, bool) int32
}

var hasTap = sync.OnceValue(func() bool {
	return bind(framework("CoreGraphics"), map[string]any{
		"CGPreflightListenEventAccess": &tap.allowed, "CGEventTapCreate": &tap.create,
		"CGEventGetIntegerValueField": &tap.integer, "CGEventGetFlags": &tap.flags, "CGEventTapEnable": &tap.enable,
	}) && bind(coreFoundation(), map[string]any{
		"CFMachPortCreateRunLoopSource": &tap.source, "CFMachPortInvalidate": &tap.invalidate,
		"CFRunLoopGetCurrent": &tap.loop, "CFRunLoopAddSource": &tap.add, "CFRunLoopRemoveSource": &tap.remove,
		"CFRunLoopRunInMode": &tap.run,
	})
})

type listener struct {
	keyWindow
	ctx      context.Context
	disabled uint32
	paused   *atomic.Uint32
}

// A single callback for all enable/disable cycles. The dedicated loop is
// the only thread touching the counters, including when draining them.
var current atomic.Pointer[listener]
var callback = sync.OnceValue(func() uintptr {
	return purego.NewCallback(func(_ uintptr, kind uint32, event, _ uintptr) uintptr {
		l := current.Load()
		if l == nil || l.ctx.Err() != nil {
			return event
		}
		if l.paused.Load() != 0 && (kind == 10 || kind == 12) {
			return event
		}
		switch kind {
		case 0xfffffffe, 0xffffffff:
			l.disabled = kind
		case 10: // keyDown
			if tap.integer(event, 8) == 0 {
				l.advance(time.Now().UnixMilli())
				countKey(&l.current, tap.integer(event, 9), tap.flags(event))
			}
		case 12: // flagsChanged: device-specific left/right masks, down only.
			code := tap.integer(event, 9)
			masks := [...]uint64{0x10, 8, 2, 1 << 16, 0x20, 1, 4, 0x40, 0x2000, 1 << 23}
			if code >= 54 && code <= 63 && tap.flags(event)&masks[code-54] != 0 {
				l.advance(time.Now().UnixMilli())
				l.current.Counts.Modifier++
				recordKeyCode(&l.current, code)
			}
		}
		return event
	})
})

func keyboardDenied() domain.Status {
	s := status("key_stats", "keyboard", domain.NeedsPermission)
	s.Permission = domain.InputMonitoring

	return s
}

var keyPollInterval = 2 * time.Second

func waitRetry(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

func (d *desktop) runKeys(ctx context.Context, _ []domain.Cursor, emit func(domain.Event) error) error {
	if !hasTap() {
		return waitStatus(ctx, emit, status("key_stats", "keyboard", domain.Unsupported))
	}
	h := health{}
	for ctx.Err() == nil {
		if !tap.allowed() {
			if err := h.report(emit, keyboardDenied()); err != nil {
				return err
			}
			if !waitRetry(ctx, keyPollInterval) {
				return nil
			}
			continue
		}
		if err := d.runTap(ctx, h, emit); err != nil {
			return err
		}
		if ctx.Err() != nil {
			return nil
		}
		if !waitRetry(ctx, keyPollInterval) {
			return nil
		}
	}
	return nil
}

func (d *desktop) runTap(ctx context.Context, h health, emit func(domain.Event) error) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	l := &listener{paused: &d.paused, ctx: ctx}
	if !current.CompareAndSwap(nil, l) {
		return h.report(emit, status("key_stats", "keyboard", domain.Error))
	}
	defer current.Store(nil)
	port := tap.create(1, 0, 1, 1<<10|1<<12, callback(), 0)
	if port == 0 {
		if !tap.allowed() {
			return h.report(emit, keyboardDenied())
		}
		return h.report(emit, status("key_stats", "keyboard", domain.Error))
	}
	defer cf.release(port)
	defer tap.invalidate(port)
	src := tap.source(0, port, 0)
	if src == 0 {
		return h.report(emit, status("key_stats", "keyboard", domain.Error))
	}
	defer cf.release(src)
	loop, mode := tap.loop(), cfString("ShihenKeyStats")
	if mode == 0 {
		return h.report(emit, status("key_stats", "keyboard", domain.Error))
	}
	defer cf.release(mode)
	tap.add(loop, src, mode)
	defer tap.remove(loop, src, mode)
	if err := h.report(emit, status("key_stats", "keyboard", domain.Active)); err != nil {
		return err
	}
	last := time.Now()
	l.advance(last.UnixMilli())
	for ctx.Err() == nil {
		if d.paused.Load() != 0 {
			tap.enable(port, false)
			// Seal only the coverage already observed before lock/sleep.
			if err := l.flush(time.UnixMilli(l.since), emit); err != nil {
				return err
			}
			for d.paused.Load() != 0 {
				select {
				case <-ctx.Done():
					return nil
				case <-time.After(500 * time.Millisecond):
				}
			}
			if !tap.allowed() {
				return h.report(emit, keyboardDenied())
			}
			last = time.Now()
			l.keyWindow = keyWindow{}
			l.advance(last.UnixMilli())
			tap.enable(port, true)
		}
		// Bounded runs let cancellation unwind on this thread even without input.
		if tap.run(mode, 0.5, false) == 1 {
			if !tap.allowed() {
				return h.report(emit, keyboardDenied())
			}
			return h.report(emit, status("key_stats", "keyboard", domain.Error))
		}
		if d.paused.Load() != 0 {
			continue
		}
		now := time.Now()
		if l.disabled != 0 || now.Sub(last) >= time.Second || l.closed.ObservedMS != 0 {
			if err := l.flush(now, emit); err != nil {
				return err
			}
			last = now
			if !tap.allowed() {
				return h.report(emit, keyboardDenied())
			}
			if l.disabled == 0xffffffff {
				return h.report(emit, status("key_stats", "keyboard", domain.Error))
			}
			if l.disabled != 0 {
				l.disabled = 0
				tap.enable(port, true)
			}
		}
	}
	return l.flush(time.Now(), emit)
}
