package diskinfo

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"
)

// Node holds allocated bytes. An empty name groups small files below the root.
type Node struct {
	Name     string
	Bytes    int64
	Dir      bool
	Children []Node
}

type Progress struct {
	Entries, Skipped int
	Bytes            int64
}

const smallFile = 1 << 20

type scanner struct {
	totalOnly bool
	root      string
	ctx       context.Context
	progress  Progress
	report    func(Progress)
	last      time.Time
	device    uint64
	seen      map[uint64]struct{}
	buf       [64 << 10]byte
}

func Measure(ctx context.Context, path string) (Progress, error) {
	_, p, err := scan(ctx, path, nil, true)
	return p, err
}

func Scan(ctx context.Context, path string, report func(Progress)) (*Node, Progress, error) {
	return scan(ctx, path, report, false)
}

func scan(ctx context.Context, path string, report func(Progress), totalOnly bool) (*Node, Progress, error) {
	if err := ctx.Err(); err != nil {
		return nil, Progress{}, err
	}
	s := scanner{totalOnly: totalOnly, ctx: ctx, root: path, report: report, seen: make(map[uint64]struct{}), last: time.Now()}
	info, err := os.Lstat(path)
	if err != nil {
		return nil, Progress{}, err
	}
	if !info.IsDir() {
		return nil, Progress{}, fmt.Errorf("%s: %w", path, os.ErrInvalid)
	}
	root := &Node{Name: path, Dir: true}
	err = s.walk(root, path)
	return root, s.progress, err
}

// Finish enumeration before descending so the entire walk needs just one
// directory handle and one batch buffer. Keep individual small files only
// at the chosen root to bound the cost of large installations.
func (s *scanner) walk(n *Node, path string) error {
	if err := s.ctx.Err(); err != nil {
		return err
	}
	var small int64
	err := s.readDir(path, func(name string, dir bool, size int64, id uint64) {
		s.progress.Entries++
		if s.progress.Entries%2048 == 0 && s.report != nil && time.Since(s.last) >= 200*time.Millisecond {
			s.report(s.progress)
			s.last = time.Now()
		}
		if !dir {
			if size <= 0 {
				return
			}
			if id != 0 {
				if _, ok := s.seen[id]; ok {
					return
				}
				s.seen[id] = struct{}{}
			}
			s.progress.Bytes += size
			if s.totalOnly {
				return
			}
			if path != s.root && size < smallFile {
				small += size
				return
			}
		}
		n.Children = append(n.Children, Node{Name: name, Dir: dir, Bytes: size})
	})
	if err != nil {
		if path == s.root || s.ctx.Err() != nil {
			return err
		}
		if !os.IsNotExist(err) {
			s.progress.Skipped++
		}
	}
	if small > 0 {
		n.Children = append(n.Children, Node{Bytes: small})
	}
	for i := range n.Children {
		c := &n.Children[i]
		if c.Dir {
			if err := s.walk(c, filepath.Join(path, c.Name)); err != nil {
				return err
			}
		}
		n.Bytes += c.Bytes
		if s.totalOnly {
			c.Children = nil
		}
	}
	if s.totalOnly {
		return s.ctx.Err()
	}
	n.Children = slices.DeleteFunc(n.Children, func(c Node) bool { return c.Bytes == 0 })
	slices.SortFunc(n.Children, func(a, b Node) int { return cmp.Or(cmp.Compare(b.Bytes, a.Bytes), cmp.Compare(a.Name, b.Name)) })
	return s.ctx.Err()
}

type visitEntry func(name string, dir bool, size int64, id uint64)
