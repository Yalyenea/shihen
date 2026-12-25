package service

import (
	"context"

	"shihen/internal/domain"
)

func (e *Engine) ReadAppTrends(ctx context.Context, h *domain.History, metric domain.ResourceMask, ids []string) (domain.AppTrends, error) {
	return e.store.ReadAppTrends(ctx, h, metric, ids)
}
