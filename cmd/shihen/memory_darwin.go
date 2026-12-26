//go:build darwin && !ios

package main

import "github.com/ebitengine/purego"

// Go's scavenger cannot return unused pages in AppKit and SQLite malloc zones.
func releaseNativeMemory() {
	var release func(uintptr, uintptr) uintptr
	purego.RegisterLibFunc(&release, purego.RTLD_DEFAULT, "malloc_zone_pressure_relief")
	release(0, 0)
}
