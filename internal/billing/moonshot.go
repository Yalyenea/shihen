package billing

import (
	"context"
	"time"

	"shihen/internal/domain"
)

func (c *client) moonshot(ctx context.Context, account domain.APIAccount, _ time.Time) (domain.APIReport, error) {
	// Regional keys are independent. Never retry a key against another region.
	var endpoint, currency string
	switch account.Provider {
	case domain.ProviderMoonshot:
		endpoint, currency = "https://api.moonshot.cn/v1/users/me/balance", "CNY"
	case domain.ProviderMoonshotIntl:
		endpoint, currency = "https://api.moonshot.ai/v1/users/me/balance", "USD"
	default:
		return domain.APIReport{}, domain.ErrAccountInvalid
	}
	var reply struct {
		Code   *int `json:"code"`
		Status bool `json:"status"`
		Data   struct {
			Available *micros `json:"available_balance"`
			Cash      *micros `json:"cash_balance"`
			Voucher   *micros `json:"voucher_balance"`
		} `json:"data"`
	}
	if err := c.get(ctx, endpoint, &reply); err != nil {
		return domain.APIReport{}, err
	}
	b := reply.Data
	if reply.Code == nil || *reply.Code != 0 || !reply.Status || b.Available == nil || b.Cash == nil || b.Voucher == nil || *b.Voucher < 0 {
		return domain.APIReport{}, domain.ErrAccountResponse
	}
	// A negative cash balance does not reduce the amount of spendable vouchers.
	return domain.APIReport{Balances: []domain.APIBalance{{
		Currency: currency, TotalMicros: int64(*b.Available),
		GrantedMicros: (*int64)(b.Voucher), ToppedUpMicros: (*int64)(b.Cash),
	}}}, nil
}
