package storage

import (
	"compress/gzip"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

const compressBackupAt = 1 << 20

// Only scheduled snapshots are archived. Manual copies and upgrade
// protection remain directly usable by SQLite and the previous release.
func archiveSnapshot(src, dest string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.CreateTemp(filepath.Dir(dest), ".shihen-archive-*")
	if err != nil {
		return err
	}
	defer os.Remove(out.Name())
	writer := gzip.NewWriter(out)
	_, err = io.Copy(writer, in)
	err = errors.Join(err, writer.Close(), out.Sync())
	if err == nil {
		if _, err = out.Seek(0, io.SeekStart); err == nil {
			err = unpackSnapshot(io.Discard, out)
		}
	}
	if err = errors.Join(err, out.Close()); err != nil {
		return err
	}
	return os.Rename(out.Name(), dest)
}

func unpackSnapshot(dst io.Writer, src io.Reader) error {
	r, err := gzip.NewReader(src)
	if err != nil {
		return err
	}
	defer r.Close()
	// Only accept a complete SQLite file. Cap expansion at the length
	// declared in its header and read through EOF to verify the gzip CRC.
	var header [100]byte
	if _, err := io.ReadFull(r, header[:]); err != nil {
		return err
	}
	page := int64(binary.BigEndian.Uint16(header[16:]))
	if page == 1 {
		page = 65536
	}
	pages := int64(binary.BigEndian.Uint32(header[28:]))
	if string(header[:16]) != "SQLite format 3\x00" || page < 512 || page&(page-1) != 0 || pages < 1 {
		return errors.New("invalid archived database header")
	}
	if _, err := dst.Write(header[:]); err != nil {
		return err
	}
	remaining := page*pages - int64(len(header))
	n, err := io.Copy(dst, io.LimitReader(r, remaining+1))
	if err != nil {
		return err
	}
	if n != remaining {
		return errors.New("archived database size mismatch")
	}
	return nil
}

// Recognize both formats so a size change or upgrade cannot create a
// second backup for the same period.
func scheduledExists(path string) (bool, error) {
	for _, candidate := range []string{path, path + ".gz"} {
		info, err := os.Lstat(candidate)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return false, err
		}
		if !info.Mode().IsRegular() || info.Size() == 0 {
			return false, errors.New("invalid backup destination")
		}
		return true, nil
	}
	return false, nil
}

// A newly created daily archive may also serve as this week's snapshot.
// Link only immutable archives, never a writable SQLite database.
func linkArchive(daily, weekly string) (bool, error) {
	if !strings.HasSuffix(daily, ".gz") {
		return false, nil
	}
	err := os.Link(daily, weekly+".gz")
	if errors.Is(err, syscall.ENOTSUP) || errors.Is(err, os.ErrPermission) {
		// Network and removable volumes may require independent files.
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("link weekly archive: %w", err)
	}
	return true, nil
}
