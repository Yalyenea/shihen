package remote

import (
	"os/exec"
	"syscall"
)

func configureSSH(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
}
