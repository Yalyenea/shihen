//go:build darwin || linux

package collector

import (
	"fmt"
	"os"
	"os/exec"
	"syscall"
)

const transcriptFlags = os.O_RDONLY | syscall.O_NOFOLLOW | syscall.O_NONBLOCK

func configureQuotaCommand(*exec.Cmd) {}

func transcriptID(_ *os.File, info os.FileInfo) (string, error) {
	stat := info.Sys().(*syscall.Stat_t)
	return fmt.Sprintf("%d:%d", stat.Dev, stat.Ino), nil
}
