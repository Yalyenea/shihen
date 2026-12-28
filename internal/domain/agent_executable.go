package domain

import "strings"

// Only specific agent executables can establish a root. Shared interpreters,
// browsers and MCP servers need a known ancestor in this or a preceding sample.
func AgentExecutable(name string) string {
	name = strings.TrimSuffix(strings.ToLower(name), ".exe")
	switch name {
	case "codex", "claude", "opencode", "qoder", "qoder-cn", "pi", "agy", "devin", "kimi", "qwen", "omp", "hermes", "copilot", "cline", "kilo", "amp":
		return name
	case "codex-cli", "codex-aarch64-apple-darwin", "codex-x86_64-apple-darwin",
		"codex-x86_64-unknown-linux-musl", "codex-aarch64-unknown-linux-musl",
		"codex-x86_64-unknown-linux-gnu", "codex-aarch64-unknown-linux-gnu",
		"codex-x86_64-pc-windows-msvc", "codex-aarch64-pc-windows-msvc":
		return "codex"
	case "claude-code":
		return "claude"
	case "qodercli":
		return "qoder"
	case "qodercli-cn":
		return "qoder-cn"
	case "kimi-code":
		return "kimi"
	case "qwen-code":
		return "qwen"
	case "github-copilot":
		return "copilot"
	}
	return ""
}
