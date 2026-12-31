package provider

import (
	"context"
	"sync"
)

// keyLocks serializes work per key. The zero value is ready to use; entries are released when unused.
type keyLocks struct {
	mu   sync.Mutex
	held map[string]*keyLock
}

type keyLock struct {
	slot chan struct{}
	refs int
}

// lock waits for key, returning ctx's error if it ends first.
func (l *keyLocks) lock(ctx context.Context, key string) (unlock func(), err error) {
	l.mu.Lock()
	if l.held == nil {
		l.held = make(map[string]*keyLock)
	}
	entry := l.held[key]
	if entry == nil {
		entry = &keyLock{slot: make(chan struct{}, 1)}
		l.held[key] = entry
	}
	entry.refs++
	l.mu.Unlock()

	release := func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		entry.refs--
		if entry.refs == 0 {
			delete(l.held, key)
		}
	}
	select {
	case entry.slot <- struct{}{}:
		return func() {
			<-entry.slot
			release()
		}, nil
	case <-ctx.Done():
		release()
		return nil, ctx.Err()
	}
}
