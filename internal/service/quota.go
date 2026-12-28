package service

import "context"

type quotaPoll struct {
	request chan struct{}
	busy    bool
}

// RefreshQuotas targets a single enabled source or all running quota readers.
// The engine owns the busy state across the dashboard and the menu bar.
func (e *Engine) RefreshQuotas(ctx context.Context, agent string) {
	_ = e.runOp(ctx, func(r *runner) {
		changed := false
		for id, p := range r.quotaPolls {
			if p.busy || agent != "all" && id != "ai:"+agent {
				continue
			}
			p.busy = true
			p.request <- struct{}{}
			changed = true
		}
		if changed {
			r.publish()
		}
	})
}
