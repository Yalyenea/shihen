package billing

import (
	"context"
	"encoding/json"
	"io"
	"math"
	"net/http"

	"shihen/internal/domain"
)

type client struct {
	http http.Client
	key  string
}

// Never return the upstream body or transport error. Both can echo credentials.
func (c *client) get(ctx context.Context, url string, dst any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return domain.ErrAccountNetwork
	}
	req.Header.Set("Authorization", "Bearer "+c.key)
	req.Header.Set("Accept", "application/json")
	return c.request(req, dst)
}

func (c *client) request(req *http.Request, dst any) error {
	raw, err := c.raw(req)
	if err != nil {
		return err
	}
	if json.Unmarshal(raw, dst) != nil {
		return domain.ErrAccountResponse
	}
	return nil
}

func (c *client) raw(req *http.Request) ([]byte, error) {
	ctx := req.Context()
	res, err := c.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, domain.ErrAccountNetwork
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusOK:
	case http.StatusUnauthorized:
		return nil, domain.ErrAccountAuth
	case http.StatusForbidden:
		return nil, domain.ErrAccountForbidden
	case http.StatusTooManyRequests:
		return nil, domain.ErrAccountRateLimit
	default:
		return nil, domain.ErrAccountResponse
	}
	const maxBody = 4 << 20
	raw, err := io.ReadAll(io.LimitReader(res.Body, maxBody+1))
	if err != nil {
		return nil, domain.ErrAccountNetwork
	}
	if len(raw) > maxBody {
		return nil, domain.ErrAccountResponse
	}
	return raw, nil
}

// DeepSeek reports decimal strings, while OpenAI and OpenRouter use numbers.
type micros int64

func (m *micros) UnmarshalJSON(raw []byte) error {
	var n json.Number
	if err := json.Unmarshal(raw, &n); err != nil {
		return domain.ErrAccountResponse
	}
	value, err := n.Float64()
	if err != nil || math.Abs(value) > 1e12 {
		return domain.ErrAccountResponse
	}
	*m = micros(math.Round(value * 1e6))
	return nil
}
