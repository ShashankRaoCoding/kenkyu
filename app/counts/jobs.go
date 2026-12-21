package counts

import (
	"context"
	"sync"
)

// jobs holds the cancel function of each count running in this process.
type jobs struct {
	mu      sync.Mutex
	running map[int64]context.CancelFunc
}

// start registers a count and returns the context it must run under.
func (j *jobs) start(id int64) context.Context {
	ctx, cancel := context.WithCancel(context.Background())
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.running == nil {
		j.running = map[int64]context.CancelFunc{}
	}
	j.running[id] = cancel
	return ctx
}

// stop cancels a count; it stays registered until done.
func (j *jobs) stop(id int64) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if cancel := j.running[id]; cancel != nil {
		cancel()
	}
}

// done forgets a count that has ended.
func (j *jobs) done(id int64) {
	j.stop(id)
	j.mu.Lock()
	defer j.mu.Unlock()
	delete(j.running, id)
}
