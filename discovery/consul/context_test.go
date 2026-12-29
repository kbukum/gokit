package consul

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kbukum/gokit/discovery"
	"github.com/kbukum/gokit/logging"
)

func providerFor(t *testing.T, handler http.HandlerFunc) *Provider {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	p, err := NewProvider(discovery.Config{}, &Config{Addr: strings.TrimPrefix(server.URL, "http://"), Scheme: "http"}, logging.NewDefault("test"))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestCallsHonorTheirContext(t *testing.T) {
	release := make(chan struct{})
	p := providerFor(t, func(_ http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	})
	t.Cleanup(func() { close(release) })

	calls := map[string]func(context.Context) error{
		"register": func(ctx context.Context) error {
			return p.Register(ctx, &discovery.ServiceInfo{ID: "a", Name: "svc", Address: "127.0.0.1", Port: 1})
		},
		"deregister": func(ctx context.Context) error { return p.Deregister(ctx, "a") },
		"health":     func(ctx context.Context) error { return p.UpdateHealth(ctx, "a", true, "") },
		"discover": func(ctx context.Context) error {
			_, err := p.Discover(ctx, "svc")
			return err
		},
	}
	for name, call := range calls {
		ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
		done := make(chan error, 1)
		go func() { done <- call(ctx) }()
		select {
		case err := <-done:
			if !errors.Is(err, context.DeadlineExceeded) {
				t.Errorf("%s: err = %v, want the deadline", name, err)
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("%s ignored its context", name)
		}
		cancel()
	}
}

func TestWatchDoesNotSpinOnAZeroIndex(t *testing.T) {
	var requests atomic.Int64
	p := providerFor(t, func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.URL.Query().Get("index") != "" {
			<-r.Context().Done()
			return
		}
		w.Header().Set("X-Consul-Index", "0")
		_, _ = w.Write([]byte("[]"))
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	updates, err := p.Watch(ctx, "svc")
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-updates:
	case <-time.After(10 * time.Second):
		t.Fatal("no initial update for a zero index")
	}
	time.Sleep(100 * time.Millisecond)
	if got := requests.Load(); got > 2 {
		t.Fatalf("requests = %d, want a blocking query after the first", got)
	}
}
