//go:build darwin && !ios

package remote

import (
	"context"

	"golang.org/x/sys/unix"
)

func platformInfo(_ context.Context, v *DeviceInfo) {
	v.Model, _ = unix.Sysctl("hw.model")
}
