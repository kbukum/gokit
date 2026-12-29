package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/kbukum/gokit/component"
	"github.com/kbukum/gokit/logging"
	"github.com/kbukum/gokit/server/middleware"
)

func TestComponentIsHealthyOnlyWhileServing(t *testing.T) {
	cfg := Config{Host: "127.0.0.1"}
	cfg.ApplyDefaults()
	cfg.Port = 0
	s := New(&cfg, logging.NewDefault("test"))
	comp := NewComponent(s)
	ctx := context.Background()

	status := func() component.HealthStatus { return comp.Health(ctx).Status }
	if got := status(); got != component.StatusUnhealthy {
		t.Fatalf("health before Start = %q", got)
	}
	if err := comp.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = comp.Stop(ctx) })
	if got := status(); got != component.StatusHealthy {
		t.Fatalf("health while serving = %q", got)
	}
	if err := s.listener.Close(); err != nil {
		t.Fatal(err)
	}
	s.serveWG.Wait()
	if got := status(); got != component.StatusUnhealthy {
		t.Fatalf("health after serving failed = %q", got)
	}
}

func TestTimeoutPassesHandlerPanicsToRecovery(t *testing.T) {
	handler := middleware.Recovery(logging.NewDefault("test"))(middleware.Timeout(time.Minute)(
		http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("boom") })))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", http.NoBody))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
}
