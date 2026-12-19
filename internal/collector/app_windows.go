package collector

import (
	"context"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"golang.org/x/sys/windows"
	"shihen/internal/domain"
)

func (d *desktop) runApp(ctx context.Context, _ []domain.Cursor, emit func(domain.Event) error) error {
	return d.watchForeground(ctx, emit)
}

func foreground() domain.Foreground {
	f := domain.Foreground{ObservedAt: time.Now(), IdleMS: new(mygo.Power.IdleTime().Milliseconds())}
	var pid uint32
	hwnd := windows.GetForegroundWindow()
	if hwnd == 0 {
		return f
	}
	if _, err := windows.GetWindowThreadProcessId(hwnd, &pid); err != nil || pid == 0 {
		return f
	}
	proc, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return f
	}
	defer windows.CloseHandle(proc)
	buf := make([]uint16, 32768)
	n := uint32(len(buf))
	if windows.QueryFullProcessImageName(proc, 0, &buf[0], &n) == nil && n > 0 {
		path := windows.UTF16ToString(buf[:n])
		f.AppID = "win:" + strings.ToLower(path)
		name := filepath.Base(path)
		f.Name = strings.TrimSuffix(name, filepath.Ext(name))
	}
	return f
}
