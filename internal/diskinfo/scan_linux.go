package diskinfo

import (
	"io"
	"os"

	"golang.org/x/sys/unix"
)

func (s *scanner) readDir(path string, visit visitEntry) error {
	f, err := os.OpenFile(path, os.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	fd := int(f.Fd())
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		return err
	}
	if s.device == 0 {
		s.device = st.Dev
	}
	if st.Dev != s.device {
		return unix.EXDEV
	}
	// A same-device bind mount can point back into the walk.
	if _, visited := s.seen[st.Ino]; visited {
		return unix.ELOOP
	}
	s.seen[st.Ino] = struct{}{}
	for s.ctx.Err() == nil {
		names, err := f.Readdirnames(256)
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		for _, name := range names {
			err := unix.Fstatat(fd, name, &st, unix.AT_SYMLINK_NOFOLLOW)
			if err == unix.ENOENT {
				continue
			}
			if err != nil || st.Dev != s.device {
				s.progress.Skipped++
				continue
			}
			switch st.Mode & unix.S_IFMT {
			case unix.S_IFDIR:
				visit(name, true, 0, 0)
			case unix.S_IFREG:
				var id uint64
				if st.Nlink > 1 {
					id = st.Ino
				}
				visit(name, false, st.Blocks*512, id)
			}
		}
	}
	return s.ctx.Err()
}
