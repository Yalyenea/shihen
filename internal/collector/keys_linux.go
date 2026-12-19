//go:build linux && !android

package collector

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"shihen/internal/domain"
)

// Keep an unordered histogram in the compositor. Only bucket totals cross
// the socket, never text, press order, event times, or the active window.
// If Shihen exits abnormally the timer removes the subscription.
const hyprCountStart = `/repl if not hl.on or not hl.timer then return "unsupported" end
local old = __shihen_key_histogram
if old then old.timer:set_enabled(false); old.stop() end
local c = {bins = {}}
local mods = {[42]=1,[54]=1,[29]=2,[97]=2,[56]=4,[100]=4,[125]=8,[126]=8}
local held = {}
function c.drain()
    local totals = {}
    for bin, n in pairs(c.bins) do
        totals[#totals+1] = bin .. ":" .. n
    end
    c.bins = {}
    table.sort(totals)
    return #totals == 0 and "-" or table.concat(totals, ",")
end
function c.stop()
    c.sub:remove()
    __shihen_key_histogram = nil
end
c.timer = hl.timer(c.stop, {timeout = 3000, type = "oneshot"})
c.sub = hl.on("input.keyboard.key", function(position, _, state)
    local cell = position - 8
    if cell < 1 or cell > 127 then cell = 0 end
    if state == 0 then
        held[cell] = nil
        return
    end
    if state ~= 1 or held[cell] then return end
    held[cell] = mods[cell] or 0
    local mask = 0
    if not mods[cell] then
        for _, flag in pairs(held) do mask = mask | flag end
    end
    if mask == 1 then mask = 0 end
    local bin = cell + 128 * mask
    c.bins[bin] = (c.bins[bin] or 0) + 1
end)
__shihen_key_histogram = c
return 0`

const hyprCountRead = `/repl local c = __shihen_key_histogram
if not c then return "expired" end
c.timer:set_timeout(3000)
return c.drain()`

const hyprCountStop = `/repl local c = __shihen_key_histogram
if not c then return "expired" end
c.timer:set_enabled(false)
c.stop()
return c.drain()`

func (d *desktop) runKeys(ctx context.Context, _ []domain.Cursor, emit func(domain.Event) error) error {
	sig, dir := os.Getenv("HYPRLAND_INSTANCE_SIGNATURE"), os.Getenv("XDG_RUNTIME_DIR")
	if !filepath.IsLocal(sig) || filepath.Base(sig) != sig || !filepath.IsAbs(dir) {
		return waitStatus(ctx, emit, status("key_stats", "keyboard", domain.Unsupported))
	}
	path := filepath.Join(dir, "hypr", sig, ".socket.sock")
	k := hyprCounter{request: func(ctx context.Context, cmd string) (string, error) {
		c, err := (&net.Dialer{Timeout: 200 * time.Millisecond}).DialContext(ctx, "unix", path)
		if err != nil {
			return "", err
		}
		defer c.Close()
		if err := c.SetDeadline(time.Now().Add(300 * time.Millisecond)); err != nil {
			return "", err
		}
		if _, err := io.WriteString(c, cmd); err != nil {
			return "", err
		}
		b, err := io.ReadAll(io.LimitReader(c, 32<<10))
		return strings.TrimSpace(string(b)), err
	}}
	h := health{}
	err := poll(ctx, time.Second, func() error {
		state, err := k.sample(ctx, time.Now(), emit)
		if ctx.Err() != nil {
			return nil
		}
		if err != nil {
			return err
		}
		if state == domain.Unsupported {
			return waitStatus(ctx, emit, status("key_stats", "keyboard", state))
		}
		s := status("key_stats", "keyboard", state)
		if state == domain.NeedsPermission {
			s.Permission = domain.DesktopSession
		}
		return h.report(emit, s)
	})
	if err != nil {
		k.stop()
		return err
	}
	return k.finish(time.Now(), emit)
}

type hyprCounter struct {
	request func(context.Context, string) (string, error)
	window  keyWindow
	active  bool
}

func (k *hyprCounter) stop() (string, error) {
	if !k.active {
		return "", nil
	}
	k.active = false
	return k.request(context.Background(), hyprCountStop)
}

func (k *hyprCounter) finish(now time.Time, emit func(domain.Event) error) error {
	if !k.active {
		return nil
	}
	// The collector context has already been cancelled. Socket deadlines still apply.
	locked, err := k.request(context.Background(), "/locked")
	reply, stopErr := k.stop()
	if err != nil || locked != "false" || stopErr != nil || reply == "expired" {
		return stopErr
	}
	return k.flush(reply, now, emit)
}

func (k *hyprCounter) flush(reply string, now time.Time, emit func(domain.Event) error) error {
	if reply != "-" {
		for entry := range strings.SplitSeq(reply, ",") {
			cell, count, ok := strings.Cut(entry, ":")
			bin, binErr := strconv.ParseUint(cell, 10, 11)
			n, countErr := strconv.ParseUint(count, 10, 32)
			if !ok || binErr != nil || countErr != nil || n == 0 {
				return errors.New("invalid keyboard histogram")
			}
			addPCBucket(&k.window.current, int(bin), int64(n))
		}
	}
	return k.window.flush(now, emit)
}

func (k *hyprCounter) sample(ctx context.Context, now time.Time, emit func(domain.Event) error) (domain.State, error) {
	locked, err := k.request(ctx, "/locked")
	if ctx.Err() != nil {
		return "", nil
	}
	if err != nil || locked != "false" {
		k.stop()
		switch {
		case errors.Is(err, os.ErrPermission):
			return domain.NeedsPermission, nil
		case err != nil:
			return domain.Error, nil
		case locked == "true":
			return domain.Active, nil
		default:
			return domain.Unsupported, nil
		}
	}
	if k.active {
		reply, err := k.request(ctx, hyprCountRead)
		if err != nil {
			if ctx.Err() != nil {
				return "", nil
			}
			k.stop()
			return domain.Error, nil
		}
		if reply != "expired" {
			return domain.Active, k.flush(reply, now, emit)
		}
		// Hyprland drops all Lua subscriptions on a configuration reload.
	}
	k.window = keyWindow{}
	k.active = true
	reply, err := k.request(ctx, hyprCountStart)
	if err != nil {
		k.stop()
		return domain.Error, nil
	}
	if reply != "0" {
		k.stop()
		return domain.Unsupported, nil
	}
	k.window.advance(now.UnixMilli())
	return domain.Active, nil
}
