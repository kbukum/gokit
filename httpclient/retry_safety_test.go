package httpclient_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kbukum/gokit/httpclient"
	"github.com/kbukum/gokit/resilience"
)

func retryingClient(t *testing.T, status int) (client *httpclient.Adapter, bodies func() []string) {
	t.Helper()
	var mu sync.Mutex
	var seen []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		seen = append(seen, string(body))
		mu.Unlock()
		w.WriteHeader(status)
	}))
	t.Cleanup(server.Close)
	policy := resilience.NewPolicy().
		WithRetry(resilience.RetryConfig{MaxAttempts: 3, InitialBackoff: time.Millisecond, MaxBackoff: time.Millisecond}).
		WithCircuitBreaker(resilience.CircuitBreakerConfig{MaxFailures: 100})
	client, err := httpclient.New(httpclient.Config{BaseURL: server.URL, ResiliencePolicy: policy})
	if err != nil {
		t.Fatal(err)
	}
	return client, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return seen
	}
}

func TestRetriesOnlyRepeatableRequests(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		req   httpclient.Request
		tries int
	}{
		"post":            {req: httpclient.Request{Method: http.MethodPost, Body: "order"}, tries: 1},
		"patch":           {req: httpclient.Request{Method: http.MethodPatch, Body: "order"}, tries: 1},
		"get":             {req: httpclient.Request{Method: http.MethodGet}, tries: 3},
		"idempotent post": {req: httpclient.Request{Method: http.MethodPost, Body: "order", Idempotent: true}, tries: 3},
		"stream body":     {req: httpclient.Request{Method: http.MethodPut, Body: io.MultiReader(strings.NewReader("order"))}, tries: 1},
		"stream upload": {req: httpclient.Request{Method: http.MethodPut, Body: &httpclient.MultipartBody{
			Files: []httpclient.FileField{{FieldName: "f", FileName: "a", Reader: strings.NewReader("order")}},
		}}, tries: 1},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			client, bodies := retryingClient(t, http.StatusServiceUnavailable)
			tc.req.Path = "/"
			if _, err := client.Do(context.Background(), tc.req); err == nil {
				t.Fatal("want error")
			}
			got := bodies()
			if len(got) != tc.tries {
				t.Fatalf("attempts = %d, want %d", len(got), tc.tries)
			}
			if tc.req.Body != nil && !strings.Contains(got[len(got)-1], "order") {
				t.Fatalf("a retry lost the body: %q", got)
			}
		})
	}
}

func TestClientErrorsDoNotOpenTheBreaker(t *testing.T) {
	t.Parallel()
	policy := resilience.NewPolicy().WithCircuitBreaker(resilience.CircuitBreakerConfig{MaxFailures: 1, Timeout: time.Hour})
	server := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(server.Close)
	client, err := httpclient.New(httpclient.Config{BaseURL: server.URL, ResiliencePolicy: policy})
	if err != nil {
		t.Fatal(err)
	}
	for range 3 {
		_, err := client.Do(context.Background(), httpclient.Request{Method: http.MethodGet, Path: "/missing"})
		if !httpclient.IsNotFound(err) {
			t.Fatalf("error = %v, want not found", err)
		}
	}
}
