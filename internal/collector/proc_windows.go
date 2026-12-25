package collector

import (
	"context"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"shihen/internal/domain"
)

type processScanner struct{ buf []byte }

func (s *processScanner) scan(ctx context.Context, off domain.ResourceMask, dst, prev map[int32]processReading) {
	// Reuse the executable identity until a process exits or its PID is recycled.
	if s.buf == nil {
		s.buf = make([]byte, 1<<20)
	}
	var size uint32
	for {
		err := windows.NtQuerySystemInformation(windows.SystemProcessInformation, unsafe.Pointer(&s.buf[0]), uint32(len(s.buf)), &size)
		if err == nil {
			break
		}
		if err != windows.STATUS_INFO_LENGTH_MISMATCH || size <= uint32(len(s.buf)) || size > 64<<20 {
			return
		}
		s.buf = make([]byte, size+size/4)
	}
	const header = uint32(unsafe.Sizeof(windows.SYSTEM_PROCESS_INFORMATION{}))
	for pos := uint32(0); pos+header <= size && ctx.Err() == nil; {
		info := (*windows.SYSTEM_PROCESS_INFORMATION)(unsafe.Pointer(&s.buf[pos]))
		if pid := int32(info.UniqueProcessID); pid > 0 && info.ImageName.Length != 0 {
			image := info.ImageName.String()
			name := image
			if len(image) > 4 && strings.EqualFold(image[len(image)-4:], ".exe") {
				name = image[:len(image)-4]
			}
			cur := processReading{name: name, parent: int32(info.InheritedFromUniqueProcessID), start: uint64(info.CreateTime)}
			if old, ok := prev[pid]; ok && old.start == cur.start && old.name == name {
				cur.id = old.id
			} else {
				cur.id = windowsExecutableID(pid, image)
			}
			if off&domain.CPU == 0 {
				cur.cpu = time.Duration(info.UserTime+info.KernelTime) * 100 * time.Nanosecond
			}
			if off&domain.Memory == 0 {
				cur.rss = int64(info.WorkingSetSize)
			}
			// Windows transfer counters cover process I/O, not only physical disk I/O.
			if off&domain.Disk == 0 && info.ReadTransferCount >= 0 && info.WriteTransferCount >= 0 {
				cur.read, cur.written = uint64(info.ReadTransferCount), uint64(info.WriteTransferCount)
				cur.hasIO = true
			}
			dst[pid] = cur
		}
		if info.NextEntryOffset < header || info.NextEntryOffset > size-pos {
			break
		}
		pos += info.NextEntryOffset
	}
}

func windowsExecutableID(pid int32, image string) string {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err == nil {
		defer windows.CloseHandle(h)
		var buf [1024]uint16
		n := uint32(len(buf))
		if windows.QueryFullProcessImageName(h, 0, &buf[0], &n) == nil && n > 0 {
			return domain.ExecutableID(strings.ToLower(windows.UTF16ToString(buf[:n])))
		}
	}
	return "proc:" + strings.ToLower(image)
}
