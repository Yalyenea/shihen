package diskinfo

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestScanBundle(t *testing.T) {
	root := t.TempDir()
	app := filepath.Join(root, "测试.app", "Contents")
	if err := os.MkdirAll(app, 0755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(app, "data")
	if err := os.WriteFile(file, make([]byte, 2<<20), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(file, file+".link"); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		if err := os.Symlink(root, filepath.Join(app, "cycle")); err != nil {
			t.Fatal(err)
		}
	}
	for i := range 600 {
		if err := os.Mkdir(filepath.Join(root, "empty-"+string(rune(0x4e00+i))), 0755); err != nil {
			t.Fatal(err)
		}
	}
	n, p, err := Scan(t.Context(), root, nil)
	if err != nil {
		t.Fatal(err)
	}
	if p.Skipped != 0 || p.Entries != 604 || n.Bytes != 2<<20 || p.Bytes != n.Bytes || len(n.Children) != 1 || n.Children[0].Name != "测试.app" || n.Children[0].Bytes != n.Bytes {
		t.Fatalf("unexpected scan: %+v %+v", p, n)
	}
}

func TestScanCancellationAndMissingRoot(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, err := Scan(ctx, t.TempDir(), nil); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, _, err := Scan(t.Context(), filepath.Join(t.TempDir(), "missing"), nil); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
}
