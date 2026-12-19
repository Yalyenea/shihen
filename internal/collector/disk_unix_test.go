//go:build darwin || linux

package collector

import (
	"testing"

	"golang.org/x/sys/unix"
	"shihen/internal/domain"
)

func checkDiskSpace(t *testing.T, p domain.SystemPoint) {
	t.Helper()
	var fs unix.Statfs_t
	if err := unix.Statfs("/", &fs); err != nil {
		t.Fatal(err)
	}
	total, free := int64(fs.Blocks)*int64(fs.Bsize), int64(fs.Bfree)*int64(fs.Bsize)
	// Allow concurrent writes between samples, but catch mixing volume and container usage.
	diff := *p.DiskTotal - *p.DiskUsed - free
	if *p.DiskTotal != total || diff < -total/100 || diff > total/100 {
		t.Fatalf("disk used=%d total=%d, filesystem free=%d total=%d", *p.DiskUsed, *p.DiskTotal, free, total)
	}
}
