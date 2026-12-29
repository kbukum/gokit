package middleware

import (
	"container/list"
	"context"
	"errors"
	"sync"
	"time"

	"github.com/kbukum/gokit/messaging"
)

// DedupConfig configures the deduplication middleware.
type DedupConfig struct {
	// KeyFunc extracts the dedup key from a message. Default: message "message-id" header.
	KeyFunc func(messaging.Message) string

	// WindowSize is the maximum number of entries in the dedup cache.
	// Oldest entries are evicted when the limit is reached. Default: 10000.
	WindowSize int

	// TTL is how long an entry is retained before it is considered expired. Default: 5 minutes.
	TTL time.Duration
}

func (c *DedupConfig) applyDefaults() {
	if c.KeyFunc == nil {
		c.KeyFunc = func(msg messaging.Message) string {
			return msg.Headers["message-id"]
		}
	}
	if c.WindowSize <= 0 {
		c.WindowSize = 10000
	}
	if c.TTL <= 0 {
		c.TTL = 5 * time.Minute
	}
}

type dedupEntry struct {
	key  string
	seen time.Time
	done bool
}

type dedupState int

const (
	dedupNew dedupState = iota
	dedupBusy
	dedupDone
)

// ErrDuplicateInFlight reports a duplicate delivered while the first copy is still being handled.
var ErrDuplicateInFlight = errors.New("messaging: duplicate message is still being handled")

// dedupCache is a bounded LRU cache with TTL support.
type dedupCache struct {
	mu      sync.Mutex
	entries *list.List
	index   map[string]*list.Element
	maxSize int
	ttl     time.Duration
	nowFunc func() time.Time // for testing
}

func newDedupCache(maxSize int, ttl time.Duration) *dedupCache {
	return &dedupCache{
		entries: list.New(),
		index:   make(map[string]*list.Element, maxSize),
		maxSize: maxSize,
		ttl:     ttl,
		nowFunc: time.Now,
	}
}

// reserve claims key for one delivery, or reports that it is being handled or already succeeded.
func (c *dedupCache) reserve(key string) dedupState {
	c.mu.Lock()
	defer c.mu.Unlock()

	now := c.nowFunc()

	if elem, ok := c.index[key]; ok {
		entry := elem.Value.(*dedupEntry)
		if !entry.done {
			return dedupBusy
		}
		if now.Sub(entry.seen) < c.ttl {
			// Move to front (most recently seen).
			c.entries.MoveToFront(elem)
			entry.seen = now
			return dedupDone
		}
		// Expired — remove and re-add below.
		c.entries.Remove(elem)
		delete(c.index, key)
	}

	// Evict oldest if at capacity.
	for c.entries.Len() >= c.maxSize {
		back := c.entries.Back()
		if back == nil {
			break
		}
		old := c.entries.Remove(back).(*dedupEntry)
		delete(c.index, old.key)
	}

	elem := c.entries.PushFront(&dedupEntry{key: key, seen: now})
	c.index[key] = elem
	return dedupNew
}

// settle records a successful delivery, or forgets a failed one so it can be redelivered.
func (c *dedupCache) settle(key string, succeeded bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	elem, ok := c.index[key]
	if !ok {
		return
	}
	if !succeeded {
		c.entries.Remove(elem)
		delete(c.index, key)
		return
	}
	entry := elem.Value.(*dedupEntry)
	entry.done, entry.seen = true, c.nowFunc()
}

// DedupHandler wraps a MessageHandler with deduplication logic.
// A message whose key already succeeded within the TTL window is skipped. A failed delivery is forgotten, so its
// redelivery runs again, and a duplicate that arrives while the first copy is still being handled fails with
// [ErrDuplicateInFlight] so the broker redelivers it.
func DedupHandler(handler messaging.MessageHandler, cfg DedupConfig) messaging.MessageHandler {
	cfg.applyDefaults()
	cache := newDedupCache(cfg.WindowSize, cfg.TTL)

	return func(ctx context.Context, msg messaging.Message) error {
		key := cfg.KeyFunc(msg)
		if key == "" {
			// No dedup key — always process.
			return handler(ctx, msg)
		}
		switch cache.reserve(key) {
		case dedupDone:
			return nil // duplicate — skip
		case dedupBusy:
			return ErrDuplicateInFlight
		case dedupNew:
		}
		succeeded := false
		defer func() { cache.settle(key, succeeded) }()
		err := handler(ctx, msg)
		succeeded = err == nil
		return err
	}
}
