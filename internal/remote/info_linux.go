//go:build linux && !android

package remote

import (
	"context"
	"os"
	"strings"
)

func platformInfo(_ context.Context, v *DeviceInfo) {
	if b, err := os.ReadFile("/sys/class/dmi/id/product_name"); err == nil {
		v.Model = strings.TrimSpace(string(b))
	}
	v.Desktop = os.Getenv("XDG_CURRENT_DESKTOP")
}
