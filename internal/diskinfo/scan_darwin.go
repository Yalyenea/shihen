package diskinfo

import (
	"encoding/binary"
	"syscall"
	"unsafe"

	"golang.org/x/sys/unix"
)

// getattrlistbulk returns allocated sizes and names together, without a
// separate stat per file. PACK_INVAL_ATTRS keeps the offsets fixed even
// when e.g. file-only attributes are requested for a directory.
func (s *scanner) readDir(path string, visit visitEntry) error {
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	defer unix.Close(fd)
	const common = unix.ATTR_CMN_NAME | unix.ATTR_CMN_OBJTYPE | unix.ATTR_CMN_FLAGS | unix.ATTR_CMN_FILEID
	const file = unix.ATTR_FILE_LINKCOUNT | unix.ATTR_FILE_ALLOCSIZE
	const mountStatus = 0x4 // ATTR_DIR_MOUNTSTATUS
	attrs := unix.Attrlist{Bitmapcount: unix.ATTR_BIT_MAP_COUNT, Commonattr: unix.ATTR_CMN_RETURNED_ATTRS | unix.ATTR_CMN_ERROR | common, Dirattr: mountStatus, Fileattr: file}
	u32, u64 := binary.NativeEndian.Uint32, binary.NativeEndian.Uint64
	for s.ctx.Err() == nil {
		count, _, errno := syscall.Syscall6(unix.SYS_GETATTRLISTBULK, uintptr(fd), uintptr(unsafe.Pointer(&attrs)), uintptr(unsafe.Pointer(&s.buf[0])), uintptr(len(s.buf)), unix.FSOPT_PACK_INVAL_ATTRS, 0)
		if errno == unix.EINTR {
			continue
		}
		if errno != 0 {
			return errno
		}
		if count == 0 {
			return nil
		}
		b := s.buf[:]
		for range count {
			if len(b) < 28 {
				return unix.EIO
			}
			length := int(u32(b))
			if length < 28 || length > len(b) {
				return unix.EIO
			}
			r := b[:length]
			b = b[length:]
			// length, attribute_set_t, error, attrreference_t, vnode type,
			// flags, file ID, then either mount status (directory) or link count and size (file).
			if u32(r[24:]) == uint32(unix.ENOENT) {
				continue
			}
			if u32(r[24:]) != 0 || u32(r[4:])&common != common {
				s.progress.Skipped++
				continue
			}
			if length < 56 {
				return unix.EIO
			}
			kind := u32(r[36:])
			if kind != 1 && kind != 2 {
				continue
			} // VREG, VDIR
			if kind == 2 && (u32(r[52:]) != 0 || u32(r[40:])&(unix.SF_FIRMLINK|unix.SF_DATALESS) != 0) {
				s.progress.Skipped++
				continue
			}
			start, l := 28+int(u32(r[28:])), int(u32(r[32:]))
			if l < 2 || start+l > len(r) {
				return unix.EIO
			}
			var id uint64
			var size int64
			if kind == 1 {
				if length < 64 || u32(r[16:])&file != file {
					s.progress.Skipped++
					continue
				}
				if u32(r[52:]) > 1 {
					id = u64(r[44:])
				}
				size = int64(u64(r[56:]))
			}
			var name string
			if kind == 2 || !s.totalOnly && (path == s.root || size >= smallFile) {
				name = string(r[start : start+l-1])
			}
			visit(name, kind == 2, size, id)
		}
	}
	return s.ctx.Err()
}
