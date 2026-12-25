//go:build linux && !android

package collector

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"shihen/internal/domain"
)

func desktopSocket(ctx context.Context, path string) (net.Conn, error) {
	c, err := (&net.Dialer{Timeout: 200 * time.Millisecond}).DialContext(ctx, "unix", path)
	if err != nil {
		return nil, err
	}
	if err := c.SetDeadline(time.Now().Add(300 * time.Millisecond)); err != nil {
		c.Close()
		return nil, err
	}
	return c, nil
}

func hyprLocked(ctx context.Context, path string) (bool, error) {
	c, err := desktopSocket(ctx, path)
	if err != nil {
		return false, err
	}
	defer c.Close()
	if _, err := io.WriteString(c, "/locked"); err != nil {
		return false, err
	}
	b, err := io.ReadAll(io.LimitReader(c, 32))
	return strings.TrimSpace(string(b)) == "true", err
}

func (d *desktop) probeWindow(ctx context.Context, path string, sway bool) (domain.Foreground, error) {
	if !sway {
		locked, err := hyprLocked(ctx, path)
		if err != nil || locked {
			return domain.Foreground{ObservedAt: time.Now()}, err
		}
	}
	c, err := desktopSocket(ctx, path)
	if err != nil {
		return domain.Foreground{}, err
	}
	defer c.Close()
	if d.disabled()&domain.ActivityMonitor != 0 {
		return domain.Foreground{}, nil
	}
	return queryWindow(c, sway, func(pid int) string {
		_, id := linuxExecutable("/proc/" + strconv.Itoa(pid))
		return id
	})
}

func (d *desktop) runApp(ctx context.Context, _ []domain.Cursor, emit func(domain.Event) error) error {
	path := os.Getenv("SWAYSOCK")
	sway := path != ""
	if !sway {
		sig, dir := os.Getenv("HYPRLAND_INSTANCE_SIGNATURE"), os.Getenv("XDG_RUNTIME_DIR")
		if filepath.IsLocal(sig) && filepath.Base(sig) == sig && filepath.IsAbs(dir) {
			path = filepath.Join(dir, "hypr", sig, ".socket.sock")
		}
	}
	if !filepath.IsAbs(path) {
		return waitStatus(ctx, emit, status("app_usage", "foreground", domain.Unsupported))
	}
	h := health{}
	var idle waylandIdle
	defer idle.close()
	return poll(ctx, time.Second, func() error {
		if d.disabled()&domain.ActivityMonitor != 0 {
			idle.close()
			return nil
		}
		f, err := d.probeWindow(ctx, path, sway)
		if d.disabled()&domain.ActivityMonitor != 0 {
			idle.close()
			return nil
		}
		s := status("app_usage", "foreground", domain.Active)
		if err != nil {
			s.State = domain.Error
			s.Detail = "compositor_ipc"
			if errors.Is(err, os.ErrPermission) {
				s.State = domain.NeedsPermission
				s.Permission = domain.DesktopSession
			}
			f = domain.Foreground{ObservedAt: time.Now()}
		}
		if f.AppID == "" {
			idle.close()
		} else {
			f.IdleMS = idle.elapsed(ctx, f.ObservedAt)
			state := domain.Active
			if f.IdleMS == nil {
				state = domain.Unsupported
			}
			if err := h.report(emit, status("app_usage", "idle", state)); err != nil {
				return err
			}
		}
		if err = h.report(emit, s); err != nil {
			return err
		}
		return emit(domain.Event{Foreground: &f})
	})
}

// ext-idle-notify-v1 supplies idled/resumed transitions only, without
// requesting a wl_keyboard, wl_pointer or any underlying input events.
type waylandIdle struct {
	conn    net.Conn
	since   *atomic.Int64 // zero while active, -1 on disconnect
	retryAt time.Time
}

func (w *waylandIdle) close() {
	if w.conn != nil {
		w.conn.Close()
		w.conn = nil
	}
}

func (w *waylandIdle) elapsed(ctx context.Context, now time.Time) *int64 {
	if w.conn == nil {
		if now.Before(w.retryAt) {
			return nil
		}
		w.retryAt = now.Add(30 * time.Second)
		path := os.Getenv("WAYLAND_DISPLAY")
		if !filepath.IsAbs(path) {
			dir := os.Getenv("XDG_RUNTIME_DIR")
			if !filepath.IsAbs(dir) || !filepath.IsLocal(path) {
				return nil
			}
			path = filepath.Join(dir, path)
		}
		conn, err := desktopSocket(ctx, path)
		if err != nil {
			return nil
		}
		if !subscribeIdle(conn) || conn.SetDeadline(time.Time{}) != nil {
			conn.Close()
			return nil
		}
		w.retryAt = time.Time{}
		w.conn, w.since = conn, new(atomic.Int64)
		go watchIdle(conn, w.since)
	}
	switch since := w.since.Load(); since {
	case -1:
		w.close()
		return nil
	case 0:
		return new(int64(0))
	default:
		return new(max(int64(0), now.UnixMilli()-since))
	}
}

// The Wayland wire header contains an object ID followed by two 16-bit
// fields (size and opcode) packed in one native-endian word.
func wlRead(r io.Reader) (uint32, uint16, []byte, error) {
	var header [2]uint32
	if err := binary.Read(r, binary.NativeEndian, &header); err != nil {
		return 0, 0, nil, err
	}
	size := int(header[1] >> 16)
	if size < 8 || size%4 != 0 {
		return 0, 0, nil, errors.New("invalid Wayland message size")
	}
	data := make([]byte, size-8)
	_, err := io.ReadFull(r, data)
	return header[0], uint16(header[1]), data, err
}

func wlSend(w io.Writer, object, opcode uint32, data ...uint32) bool {
	header := []uint32{object, uint32(8+4*len(data))<<16 | opcode}
	return binary.Write(w, binary.NativeEndian, append(header, data...)) == nil
}

// Object IDs on this dedicated connection: display 1, registry 2, sync 3,
// seat 4, notifier 5 and notification 6.
func subscribeIdle(rw io.ReadWriter) bool {
	if !wlSend(rw, 1, 1, 2) || !wlSend(rw, 1, 0, 3) {
		return false
	}
	var seat, notifier []byte
	for {
		obj, op, data, err := wlRead(rw)
		if err != nil || (obj == 1 && op == 0) {
			return false
		}
		if obj == 3 && op == 0 {
			break
		}
		if obj != 2 || op != 0 || len(data) < 12 {
			continue
		}
		switch string(bytes.TrimRight(data[8:len(data)-4], "\x00")) {
		case "wl_seat":
			if seat == nil {
				seat = data
			}
		case "ext_idle_notifier_v1":
			notifier = data
		}
	}
	if seat == nil || notifier == nil {
		return false
	}
	// wl_registry.bind echoes the announcement with the negotiated version
	// and the new object ID. Version 2 ignores idle inhibitors for input idle.
	bind := func(global []byte, version, id uint32) bool {
		binary.NativeEndian.PutUint32(global[len(global)-4:], version)
		msg := binary.NativeEndian.AppendUint32(nil, 2)
		msg = binary.NativeEndian.AppendUint32(msg, uint32(len(global)+12)<<16)
		msg = append(msg, global...)
		_, err := rw.Write(binary.NativeEndian.AppendUint32(msg, id))
		return err == nil
	}
	version := min(uint32(2), binary.NativeEndian.Uint32(notifier[len(notifier)-4:]))
	return bind(seat, 1, 4) && bind(notifier, version, 5) && wlSend(rw, 5, version, 6, 1000, 4)
}

func watchIdle(conn net.Conn, since *atomic.Int64) {
	defer since.Store(-1)
	for {
		obj, op, _, err := wlRead(conn)
		if err != nil || (obj == 1 && op == 0) {
			return
		}
		if obj == 6 {
			switch op {
			case 0: // idled after the requested second
				since.Store(time.Now().UnixMilli() - 1000)
			case 1: // resumed
				since.Store(0)
			}
		}
	}
}
