// Package billing reads official cloud billing endpoints without collecting prompts.
package billing

import (
	"context"
	"net/http"
	"strings"
	"time"

	"shihen/internal/domain"
)

// Fetch returns one complete, point-in-time report, independent of local agent logs.
func Fetch(ctx context.Context, account domain.APIAccount, key string, now time.Time) (domain.APIReport, error) {
	return fetch(ctx, account, key, now, nil)
}

func fetch(ctx context.Context, account domain.APIAccount, key string, now time.Time, transport http.RoundTripper) (domain.APIReport, error) {
	key = strings.TrimSpace(key)
	if key == "" || strings.ContainsAny(key, " \t\r\n") {
		return domain.APIReport{}, domain.ErrAccountAuth
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	c := client{key: key, http: http.Client{
		Transport:     transport,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
	var report domain.APIReport
	var err error
	switch account.Provider {
	case domain.ProviderOpenCodeGo, domain.ProviderOpenCodeZen:
		report, err = c.openCode(ctx, account, now)
	case domain.ProviderCommandCode:
		report, err = c.commandCode(ctx, account, now)
	case domain.ProviderAnthropic:
		report, err = c.anthropic(ctx, account, now)
	case domain.ProviderMoonshot, domain.ProviderMoonshotIntl:
		report, err = c.moonshot(ctx, account, now)
	case domain.ProviderKimi, domain.ProviderKimiIntl:
		report, err = c.kimi(ctx, account, now)
	case domain.ProviderGLM, domain.ProviderZAI:
		report, err = c.glm(ctx, account, now)
	case domain.ProviderMiniMax, domain.ProviderMiniMaxCN:
		report, err = c.miniMax(ctx, account, now)
	case domain.ProviderBailian:
		report, err = c.bailian(ctx, account, now)
	case domain.ProviderCustom:
		report, err = c.custom(ctx, account, now)
	case domain.ProviderCursor:
		report, err = c.cursor(ctx, account, now)
	case domain.ProviderCopilot:
		report, err = c.copilot(ctx, account, now)
	case domain.ProviderDevin:
		report, err = c.devin(ctx, account, now)
	case domain.ProviderDeepSeek:
		report, err = c.deepSeek(ctx)
	case domain.ProviderOpenRouter:
		report, err = c.openRouter(ctx, now)
	case domain.ProviderOpenAI:
		report, err = c.openAI(ctx, account.ProjectID, now)
	default:
		return domain.APIReport{}, domain.ErrAccountResponse
	}
	if err != nil {
		return domain.APIReport{}, err
	}
	report.AtMS = now.UnixMilli()
	return report, nil
}

type deepSeekResponse struct {
	Balances []struct {
		Currency string  `json:"currency"`
		Total    *micros `json:"total_balance"`
		Granted  *micros `json:"granted_balance"`
		Topped   *micros `json:"topped_up_balance"`
	} `json:"balance_infos"`
}

func (c *client) deepSeek(ctx context.Context) (domain.APIReport, error) {
	var reply deepSeekResponse
	if err := c.get(ctx, "https://api.deepseek.com/user/balance", &reply); err != nil {
		return domain.APIReport{}, err
	}
	return reply.report()
}

func (reply deepSeekResponse) report() (domain.APIReport, error) {
	if len(reply.Balances) == 0 {
		return domain.APIReport{}, domain.ErrAccountResponse
	}
	var r domain.APIReport
	seen := map[string]bool{}
	for _, b := range reply.Balances {
		currency := strings.ToUpper(b.Currency)
		if b.Total == nil || (currency != "CNY" && currency != "USD") || seen[currency] {
			return domain.APIReport{}, domain.ErrAccountResponse
		}
		seen[currency] = true
		r.Balances = append(r.Balances, domain.APIBalance{
			Currency: currency, TotalMicros: int64(*b.Total),
			GrantedMicros: (*int64)(b.Granted), ToppedUpMicros: (*int64)(b.Topped),
		})
	}
	return r, nil
}

func (c *client) openRouter(ctx context.Context, now time.Time) (domain.APIReport, error) {
	var key struct {
		Data struct {
			Limit     *micros `json:"limit"`
			Remaining *micros `json:"limit_remaining"`
			Day       *micros `json:"usage_daily"`
			Week      *micros `json:"usage_weekly"`
			Month     *micros `json:"usage_monthly"`
		} `json:"data"`
	}
	if err := c.get(ctx, "https://openrouter.ai/api/v1/key", &key); err != nil {
		return domain.APIReport{}, err
	}
	k := key.Data
	if k.Day == nil || k.Week == nil || k.Month == nil {
		return domain.APIReport{}, domain.ErrAccountResponse
	}
	r := domain.APIReport{
		KeyLimitMicros: (*int64)(k.Limit), KeyRemainingMicros: (*int64)(k.Remaining),
		DailyMicros: (*int64)(k.Day), WeeklyMicros: (*int64)(k.Week), MonthlyMicros: (*int64)(k.Month),
		Days: []domain.APIDay{{StartMS: now.UTC().Truncate(24 * time.Hour).UnixMilli(), Currency: "USD", CostMicros: (*int64)(k.Day)}},
	}
	var credits struct {
		Data struct {
			Total *micros `json:"total_credits"`
			Used  *micros `json:"total_usage"`
		} `json:"data"`
	}
	// A valid inference key may only see its own cap and spend. It cannot
	// tell us the account's credit balance.
	if err := c.get(ctx, "https://openrouter.ai/api/v1/credits", &credits); err != nil {
		if err == domain.ErrAccountForbidden {
			return r, nil
		}
		return domain.APIReport{}, err
	}
	if credits.Data.Total == nil || credits.Data.Used == nil {
		return domain.APIReport{}, domain.ErrAccountResponse
	}
	r.Balances = []domain.APIBalance{{Currency: "USD", TotalMicros: int64(*credits.Data.Total - *credits.Data.Used)}}
	return r, nil
}
