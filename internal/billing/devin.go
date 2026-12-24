package billing

import (
	"context"
	"fmt"
	"regexp"
	"time"

	"shihen/internal/domain"
)

var devinOrg = regexp.MustCompile(`^org-[a-zA-Z0-9_-]{1,124}$`)

// Devin uses fixed 08:00 UTC day boundaries, even during daylight saving.
// ACUs cover enterprise products beyond model calls and cannot be added to tokens.
func (c *client) devin(ctx context.Context, account domain.APIAccount, now time.Time) (domain.APIReport, error) {
	scope := "enterprise"
	if account.ProjectID != "" {
		if !devinOrg.MatchString(account.ProjectID) {
			return domain.APIReport{}, domain.ErrAccountInvalid
		}
		scope = "organizations/" + account.ProjectID
	}
	const offset = 8 * time.Hour
	today := now.UTC().Add(-offset).Truncate(24 * time.Hour).Add(offset)
	start := today.AddDate(0, 0, -29)
	url := fmt.Sprintf("https://api.devin.ai/v3/%s/consumption/daily?time_after=%d&time_before=%d", scope, start.Unix(), now.Unix())
	var data struct {
		Total *float64 `json:"total_acus"`
	}
	if err := c.get(ctx, url, &data); err != nil {
		return domain.APIReport{}, err
	}
	if data.Total == nil || *data.Total < 0 {
		return domain.APIReport{}, domain.ErrAccountResponse
	}
	return domain.APIReport{Plan: "Enterprise", Windows: []domain.APIWindow{{Label: "30d", Unit: "ACU", Used: data.Total}}}, nil
}
