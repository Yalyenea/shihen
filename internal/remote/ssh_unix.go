//go:build !windows

package remote

import "os/exec"

func configureSSH(*exec.Cmd) {}
