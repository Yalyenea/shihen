//go:build darwin && !ios

package collector

import (
	"bufio"
	"context"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
)

type netCounter struct {
	name string
	rx   uint64
	tx   uint64
}

// nettopStream runs a single long-lived `/usr/bin/nettop` process to collect per-PID
// external network byte counters without root privileges or private framework ABI coupling.
type nettopStream struct {
	seconds int
	mu      sync.Mutex
	latest  map[int32]netCounter
}

func startNettop(ctx context.Context, seconds int) *nettopStream {
	ns := &nettopStream{seconds: seconds}
	go ns.loop(ctx)
	return ns
}

func (ns *nettopStream) snapshot() map[int32]netCounter {
	ns.mu.Lock()
	defer ns.mu.Unlock()
	return ns.latest
}

func (ns *nettopStream) loop(ctx context.Context) {
	for ctx.Err() == nil {
		ns.runOnce(ctx)
		select {
		case <-ctx.Done():
			return
		case <-time.After(3 * time.Second):
		}
	}
}

func (ns *nettopStream) runOnce(ctx context.Context) {
	cmd := exec.CommandContext(ctx, "/usr/bin/nettop",
		"-P", "-L", "0", "-s", strconv.Itoa(ns.seconds), "-n", "-x", "-t", "external", "-J", "bytes_in,bytes_out",
	)
	// macOS stdio otherwise buffers several samples before flushing to the pipe.
	cmd.Env = append(cmd.Environ(), "STDBUF1=L")
	// Keep stdin open: macOS nettop -L 0 busy-spins at 100%+ CPU if stdin returns immediate EOF (/dev/null).
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return
	}
	defer func() { _ = stdin.Close() }()

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return
	}
	if err := cmd.Start(); err != nil {
		return
	}
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 64*1024), 1024*1024)

	var frame map[int32]netCounter
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, ",bytes_in,bytes_out") {
			if len(frame) > 0 {
				ns.mu.Lock()
				ns.latest = frame
				ns.mu.Unlock()
			}
			frame = make(map[int32]netCounter, 64)
			continue
		}
		if frame == nil {
			continue
		}
		if pid, c, ok := parseNettopLine(line); ok {
			frame[pid] = c
		}
	}
	// A scanner error can leave nettop blocked writing to an unread pipe.
	if scanner.Err() != nil {
		_ = cmd.Process.Kill()
	}
	_ = cmd.Wait()
	ns.mu.Lock()
	ns.latest = nil
	ns.mu.Unlock()
}

// parseNettopLine parses lines formatted as "<name>.<pid>,<bytes_in>,<bytes_out>,".
func parseNettopLine(line string) (int32, netCounter, bool) {
	line = strings.TrimSuffix(line, ",")
	last := strings.LastIndexByte(line, ',')
	if last < 0 {
		return 0, netCounter{}, false
	}
	first := strings.LastIndexByte(line[:last], ',')
	if first < 0 {
		return 0, netCounter{}, false
	}
	parts := [3]string{line[:first], line[first+1 : last], line[last+1:]}
	dot := strings.LastIndexByte(parts[0], '.')
	if dot <= 0 || dot >= len(parts[0])-1 {
		return 0, netCounter{}, false
	}
	pid, err := strconv.ParseInt(parts[0][dot+1:], 10, 32)
	if err != nil || pid <= 0 {
		return 0, netCounter{}, false
	}
	rx, err1 := strconv.ParseUint(strings.TrimSpace(parts[1]), 10, 64)
	tx, err2 := strconv.ParseUint(strings.TrimSpace(parts[2]), 10, 64)
	if err1 != nil || err2 != nil {
		return 0, netCounter{}, false
	}
	return int32(pid), netCounter{
		name: parts[0][:dot],
		rx:   rx,
		tx:   tx,
	}, true
}
