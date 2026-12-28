package diskinfo

import (
	"encoding/binary"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

func (s *scanner) readDir(path string, visit visitEntry) error {
	native := path
	if len(path) >= 248 && !strings.HasPrefix(path, `\\?\`) {
		if strings.HasPrefix(path, `\\`) {
			native = `\\?\UNC\` + path[2:]
		} else {
			native = `\\?\` + path
		}
	}
	name, err := windows.UTF16PtrFromString(native)
	if err != nil {
		return err
	}
	h, err := windows.CreateFile(name, windows.FILE_LIST_DIRECTORY, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	u32, u64 := binary.LittleEndian.Uint32, binary.LittleEndian.Uint64
	for s.ctx.Err() == nil {
		b := s.buf[:]
		err := windows.GetFileInformationByHandleEx(h, windows.FileIdBothDirectoryInfo, &b[0], uint32(len(b)))
		if err == windows.ERROR_NO_MORE_FILES {
			return nil
		}
		if err != nil {
			return err
		}
		// FILE_ID_BOTH_DIR_INFO includes the allocated size and file ID
		// for deduplicating hard links without opening individual files.
		for {
			if len(b) < 104 {
				return windows.ERROR_INVALID_DATA
			}
			next, attrs, l := int(u32(b)), u32(b[56:]), int(u32(b[60:]))
			if l < 2 || 104+l > len(b) || next > len(b) {
				return windows.ERROR_INVALID_DATA
			}
			name := windows.UTF16ToString(unsafe.Slice((*uint16)(unsafe.Pointer(&b[104])), l/2))
			// Links and junctions are intentionally outside the walk.
			if attrs&windows.FILE_ATTRIBUTE_REPARSE_POINT == 0 && name != "." && name != ".." {
				if attrs&windows.FILE_ATTRIBUTE_DIRECTORY != 0 {
					visit(name, true, 0, 0)
				} else {
					visit(name, false, int64(u64(b[48:])), u64(b[96:]))
				}
			}
			if next == 0 {
				break
			}
			b = b[next:]
		}
	}
	return s.ctx.Err()
}
