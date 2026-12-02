package accrual

import (
	"context"
	"sync"
	"time"
)

type gate struct {
	mu    sync.Mutex
	until time.Time
}

func (g *gate) Pause(d time.Duration) {
	until := time.Now().Add(d)

	g.mu.Lock()
	defer g.mu.Unlock()

	if until.After(g.until) {
		g.until = until
	}
}

func (g *gate) Wait(ctx context.Context) error {
	for {
		if err := ctx.Err(); err != nil {
			return err
		}

		g.mu.Lock()
		rest := time.Until(g.until)
		g.mu.Unlock()

		if rest <= 0 {
			return nil
		}

		timer := time.NewTimer(rest)

		select {
		case <-ctx.Done():
			timer.Stop()

			return ctx.Err()
		case <-timer.C:
		}
	}
}
