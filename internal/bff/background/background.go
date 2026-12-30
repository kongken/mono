// Package background runs the BFF's own work between the services: work no request asked for.
package background

import (
	"context"
	"log/slog"
	"sync/atomic"
	"time"
)

// Drain calls once until it finds less than a full batch, waits for the interval and starts over, until
// ctx ends. A failed pass is logged under name and tried again after the interval.
func Drain(ctx context.Context, name string, interval time.Duration, batch int, once func(context.Context) (int, error)) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		for {
			n, err := once(ctx)
			if err != nil && ctx.Err() == nil {
				slog.Warn(name, "error", err)
			}
			if err != nil || n < batch {
				break
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// Runner is one piece of background work that is started again when the BFF is set up again.
type Runner struct {
	stop atomic.Pointer[context.CancelFunc]
}

// Start runs the work and ends what ran before.
func (r *Runner) Start(run func(context.Context)) {
	ctx, cancel := context.WithCancel(context.Background())
	if old := r.stop.Swap(&cancel); old != nil {
		(*old)()
	}
	go run(ctx)
}

// Stop ends the work. It can be called at any time and more than once.
func (r *Runner) Stop() {
	if stop := r.stop.Swap(nil); stop != nil {
		(*stop)()
	}
}
