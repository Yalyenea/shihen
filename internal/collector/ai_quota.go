package collector

import (
	"cmp"
	"context"
	"encoding/json"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"shihen/internal/domain"
)

var quotaCLI = map[string]string{"codex": "codex", "agy": "agy", "claude": "claude", "qoder": "qodercli", "qoder-cn": "qoderclicn"}

type quotaReply struct {
	quotas      []domain.Quota
	unavailable bool
}

// Keep file scans and command results ordered on the collector goroutine.
// An explicit request joins a running poll instead of starting a second CLI.
func (s *scanner) pollUsage(ctx context.Context, home string, interval time.Duration, emit func(domain.Event) error, scan func() error) error {
	cli := quotaCLI[s.agent]
	if cli == "" {
		return s.refresh.poll(ctx, interval, scan)
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	replies := make(chan quotaReply, 1)
	c := checkpoint{Salt: s.salt}
	gen, err := json.Marshal(c)
	if err != nil {
		return err
	}
	cursor := domain.Cursor{Source: s.source, StreamHash: c.hash("quota"), Generation: string(gen)}
	const refresh = 10 * time.Minute
	cursor.UpdatedMS = s.cursors[cursor.StreamHash].UpdatedMS
	next := time.UnixMilli(cursor.UpdatedMS).Add(refresh)
	running, manual := false, false
	start := func(requested bool) {
		manual = manual || requested
		if running {
			return
		}
		next = time.Now().Add(refresh)
		path := findCLI(home, cli)
		if path == "" {
			if manual {
				replies <- quotaReply{unavailable: true}
				running = true
			}
			return
		}
		running = true
		go func() {
			child, stop := context.WithTimeout(ctx, 50*time.Second)
			defer stop()
			q := s.readQuota(child, path, home)
			select {
			case replies <- q:
			case <-ctx.Done():
			}
		}()
	}
	sample := func() error {
		// Codex normally gets limits from session logs. Only an explicit
		// request may start its app server and query the signed-in account.
		if s.agent != "codex" && !time.Now().Before(next) {
			start(false)
		}
		return scan()
	}
	tick := s.refresh.ticker(interval)
	defer tick.Stop()
	if err := sample(); err != nil {
		return err
	}
	for ctx.Err() == nil {
		select {
		case <-ctx.Done():
			return nil
		case d := <-s.refresh:
			tick.Reset(cmp.Or(d, interval))
		case <-tick.C:
			if err := sample(); err != nil {
				return err
			}
		case <-s.quotaRequests:
			start(true)
		case reply := <-replies:
			running = false
			// Both channels can become ready while scanning a large file.
			select {
			case <-s.quotaRequests:
				manual = true
			default:
			}
			if ctx.Err() != nil {
				return nil
			}
			st := status(s.source, "quota", domain.Active)
			switch {
			case len(reply.quotas) > 0:
				cursor.UpdatedMS = time.Now().UnixMilli()
				if err := emit(domain.Event{AI: &domain.AIPage{Quotas: reply.quotas, Cursors: []domain.Cursor{cursor}}}); err != nil {
					return err
				}
			case !manual && (reply.unavailable || cursor.UpdatedMS == 0):
				st.State = domain.Unsupported
			default:
				st.State, st.Detail = domain.Error, "quota_refresh"
			}
			if err := emit(domain.Event{Status: &st, QuotaRefreshed: manual}); err != nil {
				return err
			}
			manual = false
		}
	}
	return nil
}

// GUI launches on macOS usually have a system-only PATH.
func findCLI(home, name string) string {
	if p, err := exec.LookPath(name); err == nil && filepath.IsAbs(p) {
		return p
	}
	for _, dir := range []string{filepath.Join(home, ".local", "bin"), "/opt/homebrew/bin", "/usr/local/bin"} {
		if p, err := exec.LookPath(filepath.Join(dir, name)); err == nil {
			return p
		}
	}
	return ""
}

func newQuotaCommand(ctx context.Context, path, home string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Dir = home
	cmd.WaitDelay = time.Second
	configureQuotaCommand(cmd)
	return cmd
}

func quotaCommand(ctx context.Context, path, home string, args ...string) ([]byte, error) {
	return newQuotaCommand(ctx, path, home, args...).Output()
}

func (s *scanner) readQuota(ctx context.Context, path, home string) quotaReply {
	c := checkpoint{Salt: s.salt}
	switch s.agent {
	case "agy":
		// Older clients can interpret unknown subcommands as prompts.
		cmd := newQuotaCommand(ctx, path, home, "--help")
		help, err := cmd.CombinedOutput()
		if err != nil {
			return quotaReply{}
		}
		if !strings.Contains(string(help), "  usage ") {
			return quotaReply{unavailable: true}
		}
		data, err := quotaCommand(ctx, path, home, "usage", "--json")
		if err != nil {
			return quotaReply{}
		}
		var login struct{ Active string }
		if raw, err := os.ReadFile(filepath.Join(home, ".gemini", "google_accounts.json")); err == nil && json.Unmarshal(raw, &login) != nil {
			login.Active = ""
		}
		return quotaReply{quotas: c.agyQuotas(data, login.Active, time.Now())}
	case "codex":
		return quotaReply{quotas: quotaProtocol(ctx, path, home, "app-server", codexQuotaFrames)}
	case "qoder", "qoder-cn":
		return quotaReply{quotas: quotaProtocol(ctx, path, home, "--sdk", func(in io.Writer, out io.Reader) []domain.Quota { return c.qoderFrames(in, out, s.agent) })}
	case "claude":
		var auth struct {
			LoggedIn          bool
			Email, AuthMethod string
		}
		status, err := quotaCommand(ctx, path, home, "auth", "status", "--json")
		if json.Unmarshal(status, &auth) != nil {
			return quotaReply{}
		}
		if !auth.LoggedIn || auth.AuthMethod != "claude.ai" {
			return quotaReply{unavailable: true}
		}
		if err != nil {
			return quotaReply{}
		}
		data, err := quotaCommand(ctx, path, home, "--settings", `{"disableAllHooks":true}`, "--no-session-persistence", "--strict-mcp-config", "--tools", "", "--verbose", "--output-format", "json", "-p", "/usage")
		if err == nil {
			return quotaReply{quotas: c.claudeQuotas(data, auth.Email, time.Now())}
		}
	}
	return quotaReply{}
}

func (c *checkpoint) quota(provider, user, scope string, at time.Time, left float64, reset time.Time) domain.Quota {
	account := "local"
	if user != "" {
		account = c.hash("quota", provider, strings.ToLower(user))[:12]
	}
	left = math.Round(left*100) / 100
	q := domain.Quota{Provider: provider, Account: account, Scope: scope, AtMS: at.UnixMilli(), Remaining: new(left), Capacity: new(100.0), UsedPct: new(100 - left), Unit: new("percent")}
	if !reset.IsZero() {
		q.ResetMS = new(reset.UnixMilli())
	}
	return q
}

func (c *checkpoint) agyQuotas(data []byte, user string, at time.Time) []domain.Quota {
	var result struct {
		Status  string
		Command struct {
			Name string
			Data struct {
				Groups []struct {
					Buckets []struct {
						ID    string
						Left  *float64  `json:"remaining_fraction"`
						Reset time.Time `json:"reset_time"`
					}
				}
			}
		}
	}
	if json.Unmarshal(data, &result) != nil || result.Status != "SUCCESS" || result.Command.Name != "usage" {
		return nil
	}
	var out []domain.Quota
	for _, group := range result.Command.Data.Groups {
		for _, b := range group.Buckets {
			if b.Left == nil || *b.Left < 0 || *b.Left > 1 || !label.MatchString(b.ID) {
				continue
			}
			out = append(out, c.quota("agy-cli", user, b.ID, at, *b.Left*100, b.Reset))
		}
	}
	return out
}

// Use the CLI's own signed-in identity. Only daemon control frames are sent:
// Qoder can treat a slash command in print mode as a model prompt.
func quotaProtocol(ctx context.Context, path, home, arg string, read func(io.Writer, io.Reader) []domain.Quota) []domain.Quota {
	child, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := newQuotaCommand(child, path, home, arg)
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil
	}
	defer in.Close()
	out, err := cmd.StdoutPipe()
	if err != nil || cmd.Start() != nil {
		return nil
	}
	// A launcher may exit while its child still holds stdout.
	stop := context.AfterFunc(child, func() { _ = out.Close() })
	result := read(in, io.LimitReader(out, 2<<20))
	stop()
	cancel()
	_ = cmd.Wait()
	return result
}

func (c *checkpoint) qoderFrames(in io.Writer, out io.Reader, agent string) []domain.Quota {
	dec := json.NewDecoder(out)
	type controlFrame struct {
		Type     string
		Response struct {
			ID       string `json:"request_id"`
			Subtype  string
			Response struct {
				Usage struct {
					UserID    string
					ExpiresAt int64
					UserQuota struct {
						Total     float64
						Remaining *float64
					}
				}
			}
		}
	}
	var frame controlFrame
	for i, req := range []string{
		`{"type":"control_request","request_id":"init","request":{"subtype":"daemon.initialize","daemon_protocol_version":2,"sdk_version":"0.1.0","sdk_language":"go","capabilities":["multi_session_v2"],"auth":{"type":"qodercli"}}}`,
		`{"type":"control_request","request_id":"quota","request":{"subtype":"daemon.get_usage_info"}}`,
	} {
		if _, err := io.WriteString(in, req+"\n"); err != nil {
			return nil
		}
		for {
			frame = controlFrame{}
			if dec.Decode(&frame) != nil {
				return nil
			}
			if frame.Type == "control_response" && frame.Response.ID == [2]string{"init", "quota"}[i] {
				break
			}
		}
		if frame.Response.Subtype != "success" {
			return nil
		}
	}
	u := frame.Response.Response.Usage
	b := u.UserQuota
	if frame.Response.ID != "quota" || b.Total <= 0 || b.Remaining == nil || *b.Remaining < 0 || *b.Remaining > b.Total {
		return nil
	}
	var expiry time.Time
	if u.ExpiresAt > 0 {
		expiry = time.UnixMilli(u.ExpiresAt)
	}
	q := c.quota(agent, u.UserID, "Credits", time.Now(), *b.Remaining*100/b.Total, expiry)
	q.CreditsLeft, q.CreditLimit = b.Remaining, &b.Total
	return []domain.Quota{q}
}

func (c *checkpoint) claudeQuotas(data []byte, user string, at time.Time) []domain.Quota {
	var frames []struct {
		Usage *struct {
			Rates struct {
				Limits []struct {
					Kind    string
					Percent *float64
					Reset   time.Time `json:"resets_at"`
				}
			} `json:"rate_limits"`
		} `json:"usage_report"`
	}
	if json.Unmarshal(data, &frames) != nil {
		return nil
	}
	var out []domain.Quota
	for _, f := range frames {
		if f.Usage == nil {
			continue
		}
		for _, w := range f.Usage.Rates.Limits {
			if (w.Kind == "session" || w.Kind == "weekly_all") && w.Percent != nil && *w.Percent >= 0 && *w.Percent <= 100 {
				out = append(out, c.quota("anthropic", user, w.Kind, at, 100-*w.Percent, w.Reset))
			}
		}
	}
	return out
}
