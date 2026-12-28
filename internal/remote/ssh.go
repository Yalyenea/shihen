package remote

import (
	"bufio"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/netip"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"shihen/internal/domain"
	"shihen/internal/sensors"
)

//go:embed probe.sh
var shellProbe string

//go:embed probe.py
var nativeProbe string

// Normalize line endings so Windows CRLF checkouts do not break remote POSIX sh.
func normalizeLF(s string) string { return strings.ReplaceAll(s, "\r\n", "\n") }

// Select by installed capabilities before sampling. On macOS the python3
// executable can be an installer stub if developer tools are absent.
func sshProbe(temperatures bool) string {
	data, _ := json.Marshal(map[string]any{"apple": sensors.Apple, "hwmon": sensors.HWMon})
	catalog := strings.ReplaceAll(string(data), "'", "'\\''")
	// The script comes from a here-document. Keep stdin on fd 3 for
	// temperature subscriptions, changing one byte without restarting SSH.
	return `if [ -x /usr/bin/python3 ] && { [ "$(uname -s)" = Linux ] || xcode-select -p >/dev/null 2>&1; }; then
 exec /usr/bin/python3 -ISBu - "$1" '` + catalog + `' ` + temperatureFlag(temperatures) + ` 3<&0 <<'SHIHEN_PROBE'
` + strings.TrimSuffix(normalizeLF(nativeProbe), "\n") + "\nSHIHEN_PROBE\nelse\n" + normalizeLF(shellProbe) + "\nfi\n"
}

func temperatureFlag(on bool) string {
	if on {
		return "1"
	}
	return "0"
}

var (
	ErrAddress   = errors.New("invalid address")
	ErrDuplicate = errors.New("duplicate device")
	ErrSSH       = errors.New("ssh unavailable")
	ErrTrust     = errors.New("ssh host key not trusted")
	ErrAuth      = errors.New("ssh authentication failed")
	ErrProbe     = errors.New("unsupported system or incomplete sample")
	ErrOffline   = errors.New("connection lost")
	ErrTimeout   = errors.New("no recent samples")
	ErrPair      = errors.New("invalid or revoked sharing link")
	ErrVault     = errors.New("credentials unavailable")
	ErrBind      = errors.New("cannot bind sharing address")
	ErrConfig    = errors.New("device settings unavailable")
)

var sshName = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_.-]*$`)

// Accept a config alias, [user@]host[:port], or a bracketed IPv6 address.
// No user text is passed to a command shell or inserted into the script.
func sshArgs(address string, refresh domain.RefreshSeconds) ([]string, error) {
	if len(address) > 320 {
		return nil, ErrAddress
	}
	user, host, ok := strings.Cut(address, "@")
	if !ok {
		host = address
		user = ""
	} else if !sshName.MatchString(user) {
		return nil, ErrAddress
	}
	args := []string{
		"-T", "-oBatchMode=yes", "-oStrictHostKeyChecking=yes", "-oUpdateHostKeys=no",
		"-oClearAllForwardings=yes", "-oForwardAgent=no", "-oForwardX11=no", "-oPermitLocalCommand=no",
		"-oConnectTimeout=7", "-oServerAliveInterval=5", "-oServerAliveCountMax=2",
	}
	if strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") {
		host = host[1 : len(host)-1]
	} else if strings.Contains(host, ":") && net.ParseIP(host) == nil {
		name, port, err := net.SplitHostPort(host)
		n, e := strconv.ParseUint(port, 10, 16)
		if err != nil || e != nil || n == 0 {
			return nil, ErrAddress
		}
		args = append(args, "-p", strconv.Itoa(int(n)))
		host = name
	}
	if !sshName.MatchString(host) && net.ParseIP(host) == nil {
		return nil, ErrAddress
	}
	if ip, e := netip.ParseAddr(host); e == nil {
		ip = ip.Unmap()
		if ip.IsLoopback() || ip.IsUnspecified() || ip.IsMulticast() {
			return nil, ErrAddress
		}
	}
	if strings.EqualFold(host, "localhost") {
		return nil, ErrAddress
	}
	if user != "" {
		host = user + "@" + host
	}
	return append(args, "--", host, "sh", "-s", "--", strconv.Itoa(refresh.Seconds())), nil
}

type counters struct {
	sample
	TempControl         bool
	Clock, Busy, Idle   float64
	Read, Write, Rx, Tx *float64
	End                 bool
}

func (c counters) delta(prev counters, refresh domain.RefreshSeconds) sample {
	v := c.sample
	secs := c.Clock - prev.Clock
	if prev.Clock <= 0 || secs <= 0 || secs > refresh.MaxGap().Seconds() || c.Boot != prev.Boot {
		return v
	}
	busy, idle := c.Busy-prev.Busy, c.Idle-prev.Idle
	if c.CPUPct == nil && busy >= 0 && idle >= 0 && busy+idle > 0 {
		v.CPUPct = new(100 * busy / (busy + idle))
	}
	rate := func(a, b *float64) *float64 {
		if a == nil || b == nil || *a < *b {
			return nil
		}
		return new((*a - *b) / secs)
	}
	v.ReadBPS, v.WriteBPS = rate(c.Read, prev.Read), rate(c.Write, prev.Write)
	v.RxBPS, v.TxBPS = rate(c.Rx, prev.Rx), rate(c.Tx, prev.Tx)
	return v
}

type logLimit struct{ strings.Builder }

func (b *logLimit) Write(p []byte) (int, error) {
	if left := 4096 - b.Len(); left > 0 {
		b.Builder.Write(p[:min(len(p), left)])
	}
	return len(p), nil
}

type receive func(sample) error

func sshStream(parent context.Context, address string, refresh domain.RefreshSeconds, emit receive, temperatures func() bool) error {
	args, err := sshArgs(address, refresh)
	if err != nil {
		return err
	}
	if err := parent.Err(); err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	cmd := exec.CommandContext(ctx, "ssh", args...)
	configureSSH(cmd)
	if cmd.Err != nil {
		return ErrSSH
	}
	var stderr logLimit
	cmd.Stderr = &stderr
	cmd.WaitDelay = time.Second
	out, err := cmd.StdoutPipe()
	if err != nil {
		return ErrOffline
	}
	input, err := cmd.StdinPipe()
	if err != nil {
		return ErrOffline
	}
	defer input.Close()
	if err := cmd.Start(); err != nil {
		return ErrOffline
	}
	var timedOut atomic.Bool
	timer := time.AfterFunc(10*time.Second+refresh.Duration(), func() {
		timedOut.Store(true)
		cancel()
	})
	requested := temperatures()
	// A peer can close stdin during authentication. Read the exit status
	// below to distinguish that from a transport failure.
	if _, writeErr := io.WriteString(input, sshProbe(requested)); writeErr != nil {
		input.Close()
	}
	scan := bufio.NewScanner(out)
	var prev counters
	for scan.Scan() {
		var c counters
		if json.Unmarshal(scan.Bytes(), &c) != nil || !c.End || c.Clock <= 0 || c.CPUCores <= 0 {
			err = ErrProbe
			break
		}
		if want := temperatures(); c.TempControl && want != requested {
			if _, writeErr := io.WriteString(input, temperatureFlag(want)); writeErr != nil {
				err = ErrOffline
				break
			}
			requested = want
		}
		// Both platforms need a baseline for byte rates. The first iostat
		// CPU value is a since-boot average, not a live measurement.
		if prev.Clock == 0 {
			prev = c
			timer.Reset(max(8*time.Second, refresh.MaxGap()))
			continue
		}
		v := c.delta(prev, refresh)
		if !v.valid() {
			err = ErrProbe
			break
		}
		if err = emit(v); err != nil {
			break
		}
		prev = c
		timer.Reset(max(8*time.Second, refresh.MaxGap()))
	}
	// Stop the watchdog before waiting so an auth/trust failure cannot race into ErrTimeout.
	timer.Stop()
	if scan.Err() != nil && ctx.Err() == nil {
		err = ErrProbe
	}
	if err != nil {
		cancel()
	}
	_ = cmd.Wait()
	if parent.Err() != nil {
		return parent.Err()
	}
	if err != nil {
		return err
	}
	if timedOut.Load() {
		return ErrTimeout
	}
	return sshExitError(cmd.ProcessState.ExitCode(), stderr.String())
}

// OpenSSH reserves 255 for transport errors and otherwise forwards the
// remote command's exit code, including Python's status 1 on exceptions.
func sshExitError(code int, stderr string) error {
	if code > 0 && code < 255 {
		return ErrProbe
	}
	msg := strings.ToLower(stderr)
	switch {
	case strings.Contains(msg, "host key verification failed"), strings.Contains(msg, "host identification has changed"):
		return ErrTrust
	case strings.Contains(msg, "permission denied"), strings.Contains(msg, "authentication failed"):
		return ErrAuth
	case strings.Contains(msg, "not recognized"):
		return ErrProbe
	}
	return ErrOffline
}
