//go:build darwin && !ios

package remote

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os/exec"
	"testing"
	"time"
)

// Exercise the same stdin wrapper and fd 3 control channel used over SSH.
func TestDarwinProbeStream(t *testing.T) {
	if exec.Command("xcode-select", "-p").Run() != nil {
		t.Skip("system Python requires developer tools")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "sh", "-s", "--", "1")
	input, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	output, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		input.Close()
		cancel()
		if cmd.ProcessState == nil {
			_ = cmd.Wait()
		}
	}()
	if _, err = io.WriteString(input, sshProbe(false)); err != nil {
		t.Fatal(err)
	}
	scan := bufio.NewScanner(output)
	var prev counters
	for i := range 3 {
		if !scan.Scan() {
			_ = cmd.Wait()
			t.Fatalf("probe stopped on frame %d: %v %s", i, scan.Err(), stderr.String())
		}
		var c counters
		if err = json.Unmarshal(scan.Bytes(), &c); err != nil || !c.TempControl || !c.End || c.OS != "darwin" || c.Clock <= prev.Clock {
			t.Fatal("invalid probe frame", i, err)
		}
		if i > 0 {
			v := c.delta(prev, 1)
			if !v.valid() || v.CPUPct == nil || v.MemUsed == nil {
				t.Fatalf("incomplete sample %d", i)
			}
		}
		prev = c
		if i < 2 {
			if _, err = io.WriteString(input, temperatureFlag(i == 0)); err != nil {
				t.Fatal(err)
			}
		}
	}
}
