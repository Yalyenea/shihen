package remote

import (
	"bufio"
	"context"
	_ "embed"
	"math"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"shihen/internal/domain"
)

//go:embed usage.sh
var usageProbe string

type procUsage struct {
	name                  string
	parent, start, memory int64
	seconds               float64
}

func parseUsageLine(line string) (int64, procUsage, bool) {
	var fields [5]string
	for i := range fields {
		fields[i], line, _ = strings.Cut(line, " ")
	}
	pid, a := strconv.ParseInt(fields[0], 10, 32)
	parent, b := strconv.ParseInt(fields[1], 10, 32)
	mem, c := strconv.ParseInt(fields[2], 10, 64)
	seconds, d := strconv.ParseFloat(fields[3], 64)
	start, e := strconv.ParseInt(fields[4], 10, 64)
	name := strings.TrimSpace(line)
	ok := a == nil && b == nil && c == nil && d == nil && e == nil && pid > 0 && parent >= 0 && mem >= 0 && mem <= 1<<50 && seconds >= 0 && !math.IsInf(seconds, 0) && start >= 0 && name != "" && validName(name) && !strings.ContainsAny(name, "/\\")
	return pid, procUsage{name, parent, start, mem, seconds}, ok
}

func processUsage(prev, now map[int64]procUsage, elapsed float64, cores int) Usage {
	type totals struct {
		cpu float64
		mem int64
	}
	apps, agents := map[string]totals{}, map[string]totals{}
	for pid, p := range now {
		cpu := 0.
		if old, ok := prev[pid]; ok && old.name == p.name && old.start == p.start && p.start > 0 && elapsed > 0 && cores > 0 {
			cpu = max(0, 100*(p.seconds-old.seconds)/elapsed/float64(cores))
		}
		add := func(group map[string]totals, name string) {
			a := group[name]
			a.cpu += cpu
			a.mem += p.memory
			group[name] = a
		}
		add(apps, p.name)
		parent := p
		for range 64 {
			if id := domain.AgentExecutable(parent.name); id != "" {
				add(agents, id)
				break
			}
			if parent.parent <= 1 {
				break
			}
			next, ok := now[parent.parent]
			if !ok || next.start <= 0 || next.start > parent.start {
				break
			}
			parent = next
		}
	}
	var u Usage
	for name, a := range apps {
		if r := usageRow(name, a.cpu, a.mem, 0); r.valid() {
			u.Apps = append(u.Apps, r)
		}
	}
	for id, a := range agents {
		u.Agents = append(u.Agents, usageRow(id, a.cpu, a.mem, 0))
	}
	u.limit()
	return u
}

func sshUsage(parent context.Context, address string, refresh domain.RefreshSeconds, cores int, receive func(Usage) bool) error {
	args, err := sshArgs(address, refresh)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	cmd := exec.CommandContext(ctx, "ssh", args...)
	configureSSH(cmd)
	cmd.Stdin = strings.NewReader(normalizeLF(usageProbe))
	cmd.WaitDelay = time.Second
	out, err := cmd.StdoutPipe()
	if err != nil || cmd.Start() != nil {
		return ErrOffline
	}
	defer func() { cancel(); _ = cmd.Wait() }()
	timeout := max(12*time.Second, refresh.MaxGap())
	watchdog := time.AfterFunc(timeout, cancel)
	defer watchdog.Stop()
	scan := bufio.NewScanner(out)
	var previous map[int64]procUsage
	current := map[int64]procUsage{}
	var at float64
	count := 0
	for scan.Scan() {
		line := scan.Text()
		stamp, end := strings.CutPrefix(line, ". ")
		if !end {
			count++
			if count > 65536 {
				return ErrProbe
			}
			if pid, p, ok := parseUsageLine(line); ok {
				current[pid] = p
			}
			continue
		}
		now, err := strconv.ParseFloat(stamp, 64)
		if err != nil || !(now > 0) || math.IsInf(now, 0) || len(current) == 0 {
			return ErrProbe
		}
		watchdog.Reset(timeout)
		if elapsed := now - at; previous != nil && elapsed > 0 && elapsed <= refresh.MaxGap().Seconds() {
			u := processUsage(previous, current, elapsed, cores)
			if !u.valid() {
				return ErrProbe
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if !receive(u) {
				return nil
			}
		}
		previous, current, at, count = current, make(map[int64]procUsage, len(current)), now, 0
	}
	if parent.Err() != nil {
		return parent.Err()
	}
	if ctx.Err() != nil {
		return ErrTimeout
	}
	return ErrProbe
}
