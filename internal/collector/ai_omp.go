package collector

import (
	"os"
	"path/filepath"
	"runtime"
)

func (s *scanner) ompRoot(home string) {
	if dir := os.Getenv("PI_CONFIG_DIR"); dir != "" {
		s.home = expandAgentDir(home, dir)
		if !filepath.IsAbs(s.home) {
			s.home = filepath.Join(home, s.home)
		}
	}
	if dir := os.Getenv("XDG_DATA_HOME"); filepath.IsAbs(dir) && (runtime.GOOS == "linux" || runtime.GOOS == "darwin") {
		root := filepath.Join(dir, "omp")
		if info, err := os.Lstat(root); err == nil && info.IsDir() {
			s.home = root
			s.piSessions = "sessions"
		}
	}
	// PI_CODING_AGENT_DIR is also recognized by Pi. Let only one scanner
	// own that explicit location, even when it names omp's default tree.
	if dir := os.Getenv("PI_CODING_AGENT_DIR"); dir != "" && filepath.Join(expandAgentDir(home, dir), "sessions") == filepath.Join(s.home, s.piSessions) {
		s.piSessions = ""
	}
}

func ompFiles(home, root string, entries func(string) []os.DirEntry) []string {
	if root == "" {
		return nil
	}
	var files []string
	var scan func(dir string)
	scan = func(dir string) {
		for _, entry := range entries(dir) {
			path := filepath.Join(dir, entry.Name())
			if entry.Type().IsRegular() && filepath.Ext(entry.Name()) == ".jsonl" {
				files = append(files, filepath.Join(home, path))
			} else if entry.IsDir() {
				// A subagent directory sits beside the owning transcript.
				if info, err := os.Lstat(filepath.Join(home, path+".jsonl")); err == nil && info.Mode().IsRegular() {
					scan(path)
				}
			}
		}
	}
	for _, project := range entries(root) {
		if project.IsDir() {
			scan(filepath.Join(root, project.Name()))
		}
	}
	return files
}
