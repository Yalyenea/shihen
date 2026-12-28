//go:build linux && !android

package collector

import (
	"context"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	"shihen/internal/domain"
)

type processScanner struct{}

func linuxExecutable(base string) (string, string) {
	exe, err := os.Readlink(base + "/exe")
	if err != nil {
		return "", ""
	}
	exe = strings.TrimSuffix(exe, " (deleted)")
	return exe, domain.ExecutableID(exe)
}

func (*processScanner) scan(ctx context.Context, off domain.ResourceMask, dst, _ map[int32]processReading) {
	proc, err := os.Open("/proc")
	if err != nil {
		return
	}
	names, err := proc.Readdirnames(-1)
	proc.Close()
	if err != nil {
		return
	}
	for _, name := range names {
		if ctx.Err() != nil {
			return
		}
		pid, err := strconv.ParseInt(name, 10, 32)
		if err != nil || pid <= 0 {
			continue
		}
		base := "/proc/" + name
		data, err := os.ReadFile(base + "/stat")
		if err != nil {
			continue
		}
		cur, ok := parseProcStat(string(data), off)
		if !ok {
			continue
		}
		// Group helper processes by the executable, rather than the truncated comm.
		if path, id := linuxExecutable(base); id != "" {
			cur.name, cur.id = processExecutableName(path, cur.name), id
		} else {
			cur.id = "proc:" + cur.name
		}
		if off&domain.Disk == 0 {
			if data, err := os.ReadFile(base + "/io"); err == nil {
				cur.read, cur.written, cur.hasIO = parseProcIO(string(data))
			}
		}
		dst[int32(pid)] = cur
	}
}

func parseProcStat(line string, off domain.ResourceMask) (r processReading, ok bool) {
	// comm (field 2) may itself contain spaces or parentheses.
	left, right := strings.IndexByte(line, '('), strings.LastIndexByte(line, ')')
	if left < 0 || right <= left+1 {
		return r, false
	}
	fields := strings.Fields(line[right+1:])
	if len(fields) < 22 || fields[0] == "Z" {
		return r, false
	}
	flags, err := strconv.ParseUint(fields[9-3], 10, 64)
	const pfKthread = 0x00200000
	if err != nil || flags&pfKthread != 0 {
		return r, false
	}
	r.name = line[left+1 : right]
	parent, err := strconv.ParseInt(fields[4-3], 10, 32)
	if err != nil {
		return r, false
	}
	r.parent = int32(parent)
	r.start, err = strconv.ParseUint(fields[22-3], 10, 64)
	if err != nil {
		return r, false
	}
	if off&domain.CPU == 0 {
		user, e1 := strconv.ParseUint(fields[14-3], 10, 64)
		system, e2 := strconv.ParseUint(fields[15-3], 10, 64)
		if e1 != nil || e2 != nil {
			return r, false
		}
		r.cpu = time.Duration(float64(user+system) * float64(time.Second) / cpu.ClocksPerSec)
	}
	if off&domain.Memory == 0 {
		pages, err := strconv.ParseInt(fields[24-3], 10, 64)
		if err != nil || pages < 0 {
			return r, false
		}
		r.rss = pages * int64(os.Getpagesize())
	}
	return r, true
}

func parseProcIO(data string) (read, written uint64, ok bool) {
	var haveRead, haveWritten bool
	for line := range strings.SplitSeq(data, "\n") {
		key, raw, _ := strings.Cut(line, ":")
		switch key {
		case "read_bytes", "write_bytes":
			n, err := strconv.ParseUint(strings.TrimSpace(raw), 10, 64)
			if err != nil {
				return 0, 0, false
			}
			if key == "read_bytes" {
				read, haveRead = n, true
			} else {
				written, haveWritten = n, true
			}
		}
	}
	return read, written, haveRead && haveWritten
}
