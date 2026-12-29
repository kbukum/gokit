package redis

import (
	"context"
	"testing"
	"time"

	"github.com/kbukum/gokit/cache"
	"github.com/kbukum/gokit/logging"
)

func TestSetAppliesTTLLikeOtherStores(t *testing.T) {
	client, mini := newTestClient(t)
	ctx := context.Background()

	if err := client.Set(ctx, "kept", []byte("v"), time.Minute); err != nil {
		t.Fatal(err)
	}
	if err := client.Set(ctx, "kept", []byte("v"), -time.Nanosecond); err != nil {
		t.Fatal(err)
	}
	if ttl := mini.TTL("kept"); ttl != 0 {
		t.Fatalf("TTL = %v, want a negative ttl to mean no expiry, not keep the old one", ttl)
	}

	reg := cache.NewFactoryRegistry()
	if err := Register(reg); err != nil {
		t.Fatal(err)
	}
	store, err := cache.New(reg, cache.Config{Provider: cache.ProviderRedis, DefaultTTL: time.Hour}, &Config{Enabled: true, Addr: mini.Addr()}, logging.NewDefault("test"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.(cache.CloseStore).Close() })
	if err := store.Set(ctx, "default", []byte("v"), 0); err != nil {
		t.Fatal(err)
	}
	if ttl := mini.TTL("default"); ttl != time.Hour {
		t.Fatalf("TTL = %v, want the cache default", ttl)
	}
}
