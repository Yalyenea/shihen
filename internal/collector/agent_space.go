package collector

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"shihen/internal/diskinfo"
	"shihen/internal/domain"
)

// Only scan the tool's data root, never the parent of an arbitrary database.
func agentRoot(home, id string) string {
	data := os.Getenv("XDG_DATA_HOME")
	if !filepath.IsAbs(data) {
		data = filepath.Join(home, ".local", "share")
	}
	switch id {
	case "codex", "claude", "pi", "omp", "kimi", "qwen", "qoder", "qoder-cn":
		s := configuredScanner(id, home, nil)
		if id == "omp" && s.piSessions == "" {
			return ""
		}
		return s.home
	case "agy":
		return filepath.Join(home, ".gemini", "antigravity-cli")
	case "opencode":
		return filepath.Join(home, ".local", "share", "opencode")
	case "devin":
		if runtime.GOOS == "windows" {
			config, err := os.UserConfigDir()
			if err != nil {
				return ""
			}
			data = config
		}
		return filepath.Join(data, "devin", "cli")
	case "amp", "kilo":
		return filepath.Join(data, id)
	case "hermes", "copilot", "cline":
		envs := map[string][]string{"hermes": {"HERMES_HOME"}, "copilot": {"COPILOT_HOME"}, "cline": {"CLINE_SESSION_DATA_DIR", "CLINE_DATA_DIR", "CLINE_DIR"}}
		for _, key := range envs[id] {
			if dir := strings.TrimSpace(os.Getenv(key)); filepath.IsAbs(dir) {
				return dir
			}
		}
		return filepath.Join(home, "."+id)
	}
	return ""
}

// MeasureAgents visits each physical directory once per scan. A root symlink
// may relocate the agent data; links inside the walk remain out of scope.
func MeasureAgents(ctx context.Context, ids []string) []domain.AgentSpace {
	home, err := os.UserHomeDir()
	var parents []os.FileInfo
	if err == nil {
		var path string
		path, err = filepath.EvalSymlinks(home)
		for err == nil {
			var dir os.FileInfo
			dir, err = os.Stat(path)
			if err != nil {
				break
			}
			parents = append(parents, dir)
			if path == filepath.Dir(path) {
				break
			}
			path = filepath.Dir(path)
		}
	}
	seen := make(map[os.FileInfo]domain.AgentSpace)
	spaces := make([]domain.AgentSpace, 0, len(ids))
	for _, id := range ids {
		if ctx.Err() != nil {
			return nil
		}
		space := domain.AgentSpace{Reading: domain.AgentReading{Agent: id}}
		if err != nil {
			space.Partial = true
		} else {
			space = measureAgentRoot(ctx, agentRoot(home, id), parents, seen)
			space.Reading.Agent = id
		}
		spaces = append(spaces, space)
	}
	return spaces
}

func measureAgentRoot(ctx context.Context, root string, parents []os.FileInfo, seen map[os.FileInfo]domain.AgentSpace) domain.AgentSpace {
	if root == "" {
		return domain.AgentSpace{Missing: true}
	}
	path, err := filepath.EvalSymlinks(root)
	if errors.Is(err, os.ErrNotExist) {
		return domain.AgentSpace{Missing: true}
	}
	if err != nil || !filepath.IsAbs(path) || path == filepath.Dir(path) {
		return domain.AgentSpace{Partial: true}
	}
	dir, err := os.Stat(path)
	if err != nil || !dir.IsDir() {
		return domain.AgentSpace{Partial: true}
	}
	// Directory identity also catches aliases on case-insensitive volumes.
	for _, parent := range parents {
		if os.SameFile(dir, parent) {
			return domain.AgentSpace{Partial: true}
		}
	}
	for prior, space := range seen {
		if os.SameFile(prior, dir) {
			return space
		}
	}
	p, err := diskinfo.Measure(ctx, path)
	if errors.Is(err, os.ErrNotExist) {
		return domain.AgentSpace{Missing: true}
	}
	space := domain.AgentSpace{Path: path, Partial: err != nil || p.Skipped > 0}
	if err == nil {
		space.Reading.AtMS = time.Now().UnixMilli()
		space.Reading.Bytes = p.Bytes
	}
	seen[dir] = space
	return space
}
