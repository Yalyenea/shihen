package billing

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"shihen/internal/domain"
)

// Cursor's Admin API reports per-seat spend for the current billing cycle.
// Avoid retaining team member details. Reject mixed or incomplete pages.
func (c *client) cursor(ctx context.Context, _ domain.APIAccount, now time.Time) (domain.APIReport, error) {
	const maxPages = 20 // Cursor Admin API's one-minute team request budget.
	var pages, members int
	var reset int64
	var onDemand, included float64
	allIncluded := true
	seen := make(map[string]bool)
	for page := 1; ; page++ {
		body := fmt.Sprintf(`{"page":%d,"pageSize":1000}`, page)
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.cursor.com/teams/spend", strings.NewReader(body))
		if err != nil {
			return domain.APIReport{}, domain.ErrAccountNetwork
		}
		req.SetBasicAuth(c.key, "")
		req.Header.Set("Content-Type", "application/json")
		var data struct {
			TeamMemberSpend []struct {
				UserID                         string
				SpendCents, IncludedSpendCents *float64
			}
			TotalPages, TotalMembers *int
			Period                   struct{ EndDate int64 }
		}
		if err := c.request(req, &data); err != nil {
			return domain.APIReport{}, err
		}
		if data.TotalPages == nil || data.TotalMembers == nil || data.TeamMemberSpend == nil {
			return domain.APIReport{}, domain.ErrAccountResponse
		}
		if page == 1 {
			pages, members, reset = *data.TotalPages, *data.TotalMembers, data.Period.EndDate
			if pages > maxPages {
				return domain.APIReport{}, domain.ErrAccountRateLimit
			}
			if pages < 0 || members < 0 || pages == 0 && members != 0 {
				return domain.APIReport{}, domain.ErrAccountResponse
			}
		} else if *data.TotalPages != pages || *data.TotalMembers != members || data.Period.EndDate != reset {
			return domain.APIReport{}, domain.ErrAccountResponse
		}
		for _, row := range data.TeamMemberSpend {
			if row.UserID == "" || seen[row.UserID] || row.SpendCents == nil || *row.SpendCents < 0 {
				return domain.APIReport{}, domain.ErrAccountResponse
			}
			seen[row.UserID] = true
			onDemand += *row.SpendCents
			if row.IncludedSpendCents == nil {
				allIncluded = false
			} else if *row.IncludedSpendCents < 0 {
				return domain.APIReport{}, domain.ErrAccountResponse
			} else {
				included += *row.IncludedSpendCents
			}
		}
		if page >= pages {
			break
		}
	}
	if len(seen) != members {
		return domain.APIReport{}, domain.ErrAccountResponse
	}
	if reset <= now.UnixMilli() {
		reset = 0
	}
	report := domain.APIReport{Windows: []domain.APIWindow{{Label: "on-demand", Unit: "USD", Used: new(onDemand / 100), ResetMS: reset}}}
	if allIncluded && members > 0 {
		report.Windows = append(report.Windows, domain.APIWindow{Label: "included", Unit: "USD", Used: new(included / 100), ResetMS: reset})
	}
	return report, nil
}
