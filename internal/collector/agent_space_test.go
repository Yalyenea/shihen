package collector

import (
	"os"
	"path/filepath"
	"testing"

	"shihen/internal/diskinfo"
)

func TestAgentSpaceMatchesDirectoryScan(t *testing.T) {
	root := t.TempDir()
	t.Setenv("CODEX_HOME", root)
	if err := os.Mkdir(filepath.Join(root, "sessions"), 0700); err != nil {
		t.Fatal(err)
	}
	f := filepath.Join(root, "sessions", "test")
	if err := os.WriteFile(f, []byte("usage"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(f, filepath.Join(root, "copy")); err != nil {
		t.Fatal(err)
	}
	n, _, err := diskinfo.Scan(t.Context(), root, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("CLAUDE_CONFIG_DIR", root)
	spaces := MeasureAgents(t.Context(), []string{"codex", "claude"})
	v := spaces[0]
	resolved, err := filepath.EvalSymlinks(root)
	if err != nil || v.Partial || v.Path != resolved || v.Reading.Bytes != n.Bytes || v.Reading.AtMS == 0 {
		t.Fatal(v, n, err)
	}
	if spaces[1].Reading.Agent != "claude" || spaces[1].Reading.AtMS != v.Reading.AtMS || spaces[1].Reading.Bytes != v.Reading.Bytes {
		t.Fatal("shared directory was measured twice", spaces)
	}
	t.Setenv("CODEX_HOME", filepath.Join(root, "absent"))
	if missing := MeasureAgents(t.Context(), []string{"codex"})[0]; !missing.Missing {
		t.Fatal(missing, err)
	}
}

func TestAgentDirectoryLinks(t *testing.T) {
	home := t.TempDir()
	root := t.TempDir()
	link := filepath.Join(home, ".codex")
	if err := os.Symlink(root, link); err != nil {
		t.Skip(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("CODEX_HOME", link)
	t.Setenv("CLAUDE_CONFIG_DIR", home)
	t.Setenv("PI_CONFIG_DIR", root)
	t.Setenv("PI_CODING_AGENT_DIR", "")
	t.Setenv("XDG_DATA_HOME", "")
	spaces := MeasureAgents(t.Context(), []string{"codex", "claude", "omp"})
	if spaces[0].Partial || spaces[0].Missing || !spaces[1].Partial || spaces[1].Reading.AtMS != 0 || spaces[2].Path != spaces[0].Path {
		t.Fatal(spaces)
	}
}
