//go:build linux && !android

package collector

import (
	"os"
	"testing"
)

func TestLinuxProcessCounters(t *testing.T) {
	stat := "123 (example) v2) S 1 2 3 4 5 6 7 8 9 10 40 30 1 2 3 4 5 6 999 888 77"
	r, ok := parseProcStat(stat, 0)
	if !ok || r.name != "example) v2" || r.start != 999 || r.rss != int64(77*os.Getpagesize()) || r.cpu <= 0 {
		t.Fatalf("stat: %+v, ok=%v", r, ok)
	}
	if _, ok := parseProcStat("123 (short) S 1", 0); ok {
		t.Fatal("truncated stat")
	}
	read, write, ok := parseProcIO("rchar: 125\nwchar: 512\nread_bytes: 42\nwrite_bytes: 5\ncancelled_write_bytes: 77\n")
	if !ok || read != 42 || write != 5 {
		t.Fatal("wrong /proc/io counters")
	}
}
