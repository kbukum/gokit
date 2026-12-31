package httpclient_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/kbukum/gokit/httpclient"
	"github.com/kbukum/gokit/resilience"
)

func TestCrossOriginRedirectNeverReceivesAPIKey(t *testing.T) {
	t.Parallel()

	var leaked atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { leaked.Add(1) }))
	t.Cleanup(other.Close)
	var hits atomic.Int32
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/away":
			hits.Add(1)
			http.Redirect(w, r, other.URL, http.StatusTemporaryRedirect)
		case "/here":
			http.Redirect(w, r, "/done", http.StatusFound)
		default:
			_, _ = w.Write([]byte(r.Header.Get("X-API-Key")))
		}
	}))
	t.Cleanup(origin.Close)

	client, err := httpclient.New(httpclient.Config{
		BaseURL: origin.URL, Auth: httpclient.APIKeyAuth("secret"),
		ResiliencePolicy: resilience.NewPolicy().WithRetry(resilience.RetryConfig{MaxAttempts: 3}),
	})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := client.Do(context.Background(), httpclient.Request{Method: http.MethodGet, Path: "/away"}); err == nil {
		t.Fatal("cross-origin redirect must fail")
	}
	if _, err := client.DoStream(context.Background(), httpclient.Request{Method: http.MethodGet, Path: "/away"}); err == nil {
		t.Fatal("cross-origin stream redirect must fail")
	}
	if leaked.Load() != 0 {
		t.Fatalf("other origin received %d requests", leaked.Load())
	}
	if hits.Load() != 2 {
		t.Fatalf("origin hits = %d, want 2: a refused redirect must not be retried", hits.Load())
	}
	resp, err := client.Do(context.Background(), httpclient.Request{Method: http.MethodGet, Path: "/here"})
	if err != nil || string(resp.Body) != "secret" {
		t.Fatalf("same-origin redirect = %v, %v", resp, err)
	}
}
