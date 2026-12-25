package storage

import (
	"context"
	"encoding/binary"
	"fmt"
	"os"
	"strings"

	"shihen/internal/domain"
)

// The embedded SQLite omits dbstat. Incremental vacuum maintains a five-byte
// parent pointer for every non-map page, including overflow pages. Read just
// these maps (about 0.12% of a 4 KiB database), never the records themselves.
// https://www.sqlite.org/fileformat2.html#pointer_map_or_ptrmap_pages
func (s *store) space(ctx context.Context) (domain.StorageSpace, error) {
	var space domain.StorageSpace
	// The writer mutex keeps the checkpoint and the root-page list in sync.
	check, err := s.db.Query(ctx, "PRAGMA wal_checkpoint(PASSIVE)")
	if err != nil {
		return space, err
	}
	if check.Values[0][1] != check.Values[0][2] {
		return space, fmt.Errorf("incomplete SQLite checkpoint")
	}
	rows, err := s.db.Query(ctx, "SELECT rootpage,tbl_name FROM sqlite_schema WHERE rootpage>0")
	if err != nil {
		return space, err
	}
	roots := map[uint32]*int64{1: &space.Other}
	for _, row := range rows.Values {
		name := row[1].(string)
		target := &space.Other
		switch {
		case name == "app_usage":
			target = &space.Apps
		case strings.HasPrefix(name, "key_"):
			target = &space.Keys
		case name == "sys_metrics" || name == "system_anomaly":
			target = &space.System
		case name == "app_sys_metrics" || name == "resource_apps":
			target = &space.AppSystem
		case strings.HasPrefix(name, "ai_quota"):
			target = &space.Quotas
		case strings.HasPrefix(name, "api_"):
			target = &space.Accounts
		case strings.HasPrefix(name, "ai_"):
			target = &space.AIUsage
		}
		roots[uint32(row[0].(int64))] = target
	}
	if err := countPages(ctx, s.pages, roots, &space); err != nil {
		return domain.StorageSpace{}, err
	}
	return space, nil
}

func countPages(ctx context.Context, file *os.File, roots map[uint32]*int64, space *domain.StorageSpace) error {
	var header [100]byte
	if _, err := file.ReadAt(header[:], 0); err != nil {
		return err
	}
	be := binary.BigEndian
	size := int64(be.Uint16(header[16:]))
	if size == 1 {
		size = 65536
	}
	count := int64(be.Uint32(header[28:]))
	info, err := file.Stat()
	if err != nil {
		return err
	}
	if size < 512 || count < 2 || count*size != info.Size() || be.Uint32(header[52:]) == 0 {
		return fmt.Errorf("invalid SQLite pointer map header")
	}
	stride := (size-int64(header[20]))/5 + 1
	lockPage := (1<<30)/size + 1
	buf := make([]byte, size)
	parents := make([]uint32, count+1)
	for base := int64(2); base <= count; base += stride {
		if err := ctx.Err(); err != nil {
			return err
		}
		page := base
		if page == lockPage {
			page++
		}
		if _, err := file.ReadAt(buf, (page-1)*size); err != nil {
			return err
		}
		for n := page + 1; n < base+stride && n <= count; n++ {
			if n == lockPage {
				continue
			}
			entry := buf[(n-page-1)*5:]
			switch entry[0] {
			case 1: // Root
			case 2:
				space.Free += size
			case 3, 4, 5: // First overflow, subsequent overflow, B-tree child
				parents[n] = be.Uint32(entry[1:])
			default:
				return fmt.Errorf("invalid SQLite map entry at page %d", n)
			}
		}
	}
	// Compress paths so even long overflow chains are counted in linear time.
	for n := 1; n < len(parents); n++ {
		root := uint32(n)
		for steps := 0; parents[root] != 0; steps++ {
			root = parents[root]
			if int64(root) > count || steps >= len(parents) {
				return fmt.Errorf("invalid SQLite parent at page %d", n)
			}
		}
		if target := roots[root]; target != nil {
			*target += size
			for p := uint32(n); p != root; {
				next := parents[p]
				parents[p] = root
				p = next
			}
		} else if parents[n] == 0 {
			// Map and lock pages are part of database overhead.
			space.Other += size
		} else {
			return fmt.Errorf("unknown SQLite root %d", root)
		}
	}
	space.Other -= space.Free
	return nil
}
