package diskinfo

import (
	"context"
	"encoding/json"
	"os/exec"
	"path/filepath"
	"syscall"

	"golang.org/x/sys/windows"
)

func readHealth(ctx context.Context) Health {
	dir, err := windows.GetSystemDirectory()
	if err != nil {
		return Health{}
	}
	const query = `[Console]::OutputEncoding=[Text.UTF8Encoding]::new($false)
 $disk=Get-Partition -DriveLetter ($env:SystemDrive[0]) | Get-Disk
 if (@($disk).Count -ne 1) {exit}
 $r=$disk | Get-StorageReliabilityCounter -ErrorAction SilentlyContinue
 @{Device=$disk.FriendlyName; Status=[string]$disk.HealthStatus; Wear=$r.Wear; Celsius=$r.Temperature; Hours=$r.PowerOnHours} | ConvertTo-Json -Compress`
	cmd := exec.CommandContext(ctx, filepath.Join(dir, `WindowsPowerShell\v1.0\powershell.exe`), "-NoProfile", "-NonInteractive", "-Command", query)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	data, err := cmd.Output()
	var d struct {
		Health
		Status string
	}
	if err != nil || json.Unmarshal(data, &d) != nil {
		return Health{}
	}
	switch d.Status {
	case "Healthy":
		d.Passed = new(true)
	case "Warning", "Unhealthy":
		d.Passed = new(false)
	}
	return d.Health
}
