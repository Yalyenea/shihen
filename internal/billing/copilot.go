package billing

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"shihen/internal/domain"
)

var githubHandle = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,99}$`)

func (c *client) github(ctx context.Context, path string, dst any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.github.com"+path, nil)
	if err != nil {
		return domain.ErrAccountInvalid
	}
	req.Header.Set("Authorization", "Bearer "+c.key)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2026-03-10")
	return c.request(req, dst)
}

// Organization-funded seats are excluded from a user's own billing report.
// Select exactly one billing scope and keep non-Copilot products out of totals.
func (c *client) copilot(ctx context.Context, account domain.APIAccount, now time.Time) (domain.APIReport, error) {
	scope, handle := "organizations", account.ProjectID
	if handle == "" {
		var user struct{ Login string }
		if err := c.github(ctx, "/user", &user); err != nil {
			return domain.APIReport{}, err
		}
		if !githubHandle.MatchString(user.Login) {
			return domain.APIReport{}, domain.ErrAccountResponse
		}
		scope, handle = "users", user.Login
	} else if !githubHandle.MatchString(handle) {
		return domain.APIReport{}, domain.ErrAccountInvalid
	}
	var data struct {
		UsageItems []struct {
			Product, UnitType        string
			GrossQuantity, NetAmount *float64
		}
	}
	now = now.UTC()
	path := fmt.Sprintf("/%s/%s/settings/billing/ai_credit/usage?year=%d&month=%d", scope, handle, now.Year(), now.Month())
	if err := c.github(ctx, path, &data); err != nil {
		return domain.APIReport{}, err
	}
	if data.UsageItems == nil {
		return domain.APIReport{}, domain.ErrAccountResponse
	}
	var gross, net float64
	for _, row := range data.UsageItems {
		switch strings.ToLower(row.Product) {
		case "copilot", "copilot ai credits":
		case "":
			return domain.APIReport{}, domain.ErrAccountResponse
		default:
			continue
		}
		if (row.UnitType != "credits" && row.UnitType != "ai-credits") || row.GrossQuantity == nil ||
			row.NetAmount == nil || *row.GrossQuantity < 0 || *row.NetAmount < 0 {
			return domain.APIReport{}, domain.ErrAccountResponse
		}
		gross += *row.GrossQuantity
		net += *row.NetAmount
	}
	next := time.Date(now.Year(), now.Month()+1, 1, 0, 0, 0, 0, time.UTC)
	return domain.APIReport{Windows: []domain.APIWindow{
		{Label: "monthly", Unit: "credits", Used: &gross, ResetMS: next.UnixMilli()},
		{Label: "billed", Unit: "USD", Used: &net, ResetMS: next.UnixMilli()},
	}}, nil
}
