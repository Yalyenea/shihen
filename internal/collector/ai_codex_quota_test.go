package collector

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"shihen/internal/domain"
)

func TestCodexRateLimitRPC(t *testing.T) {
	const response = `{"id":1,"result":{}}
{"method":"account/rateLimits/updated","params":{}}
{"id":2,"result":{"rateLimits":{"primary":{"usedPercent":70,"windowDurationMins":300}},
"rateLimitsByLimitId":{"codex":{"primary":{"usedPercent":28,"windowDurationMins":300,"resetsAt":1800000000},"secondary":{"usedPercent":43,"windowDurationMins":10080}},
"codex_extra":{"primary":{"usedPercent":4,"windowDurationMins":60}}}}}`
	var requests bytes.Buffer
	got := codexQuotaFrames(&requests, strings.NewReader(response))
	if len(got) != 3 || got[0].Scope != "codex:300m" || *got[0].Remaining != 72 || *got[0].ResetMS != 1800000000000 || got[1].Scope != "weekly" || got[2].Scope != "codex_extra:60m" || got[0].AtMS != got[2].AtMS {
		t.Fatal(got)
	}
	var methods []string
	for _, line := range strings.Split(strings.TrimSpace(requests.String()), "\n") {
		var msg struct{ Method string }
		if err := json.Unmarshal([]byte(line), &msg); err != nil {
			t.Fatal(err)
		}
		methods = append(methods, msg.Method)
	}
	if strings.Join(methods, ",") != "initialize,initialized,account/rateLimits/read" {
		t.Fatal(methods)
	}
	for _, bad := range []string{`{"id":1,"error":{"message":"login"}}`, `{"id":1,"result":{}}{"id":2,"error":{"message":"failed"}}`, `{"id":1,"result":{}}{"id":2,"result":{"rateLimits":{"primary":{"usedPercent":-1,"windowDurationMins":300}}}}`} {
		if qs := codexQuotaFrames(&bytes.Buffer{}, strings.NewReader(bad)); len(qs) > 0 {
			t.Fatal(qs)
		}
	}
}

func TestManualCodexQuota(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX command fixture")
	}
	home := t.TempDir()
	t.Setenv("PATH", home)
	path := filepath.Join(home, "codex")
	if err := os.WriteFile(path, []byte(`#!/bin/sh
test "$1" = app-server || exit 1
IFS= read -r request
echo '{"id":1,"result":{}}'
IFS= read -r initialized
IFS= read -r limits
echo '{"id":2,"result":{"rateLimits":{"limitId":"codex","primary":{"usedPercent":25,"windowDurationMins":300}}}}'
`), 0700); err != nil {
		t.Fatal(err)
	}
	if findCLI(home, "codex") != path {
		t.Skip("test directory is not executable")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	req := make(chan struct{})
	s := newScanner("codex", home, nil)
	s.quotaRequests = req
	started := make(chan struct{})
	done := make(chan error, 1)
	var events []domain.Event
	go func() {
		done <- s.pollUsage(ctx, home, time.Hour, func(e domain.Event) error {
			events = append(events, e)
			if e.QuotaRefreshed {
				cancel()
			}
			return nil
		}, func() error { close(started); return nil })
	}()
	<-started
	select {
	case req <- struct{}{}:
	case <-ctx.Done():
		t.Fatal("manual request not accepted")
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if len(events) != 2 || events[0].AI == nil || len(events[0].AI.Quotas) != 1 || *events[0].AI.Quotas[0].Remaining != 75 || !events[1].QuotaRefreshed || events[1].Status.State != domain.Active {
		t.Fatal(events)
	}
}

func TestManualQuotaJoinsScheduledRead(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX command fixture")
	}
	home := t.TempDir()
	t.Setenv("PATH", home)
	path := filepath.Join(home, "claude")
	if err := os.WriteFile(path, []byte(`#!/bin/sh
echo request >> requests
echo '{"loggedIn":false}'
`), 0700); err != nil {
		t.Fatal(err)
	}
	if findCLI(home, "claude") != path {
		t.Skip("test directory is not executable")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	s := newScanner("claude", home, nil)
	requests := make(chan struct{}, 1)
	s.quotaRequests = requests
	var result domain.Event
	err := s.pollUsage(ctx, home, time.Hour, func(e domain.Event) error {
		if e.QuotaRefreshed {
			result = e
			cancel()
		}
		return nil
	}, func() error {
		// The scheduled command has already started. Queue the click during discovery.
		requests <- struct{}{}
		return nil
	})
	if err != nil || result.Status == nil || result.Status.Detail != "quota_refresh" {
		t.Fatal(err, result.Status)
	}
	if b, err := os.ReadFile(filepath.Join(home, "requests")); err != nil || string(b) != "request\n" {
		t.Fatal("overlapping commands", err, string(b))
	}
}
