package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestGinCORS(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cfg := &CORSConfig{
		AllowedOrigins:   []string{"https://app.example"},
		AllowedMethods:   []string{"GET", "POST"},
		AllowedHeaders:   []string{"X-Custom"},
		AllowCredentials: true,
	}
	r := gin.New()
	r.Use(GinCORS(cfg))
	r.GET("/", func(c *gin.Context) { c.Status(http.StatusOK) })

	// Preflight
	req := httptest.NewRequest(http.MethodOptions, "/", http.NoBody)
	req.Header.Set("Origin", "https://app.example")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusNoContent {
		t.Errorf("preflight: got %d want 204", w.Code)
	}
	if w.Header().Get("Access-Control-Allow-Origin") != "https://app.example" {
		t.Errorf("origin header missing: %v", w.Header())
	}
	if w.Header().Get("Access-Control-Allow-Credentials") != "true" {
		t.Errorf("credentials header missing")
	}

	// Disallowed origin → no CORS headers.
	req = httptest.NewRequest(http.MethodGet, "/", http.NoBody)
	req.Header.Set("Origin", "https://evil")
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Errorf("origin should be blocked")
	}

	// Wildcard.
	r2 := gin.New()
	r2.Use(GinCORS(&CORSConfig{AllowedOrigins: []string{"*"}}))
	r2.GET("/", func(c *gin.Context) { c.Status(http.StatusOK) })
	req = httptest.NewRequest(http.MethodGet, "/", http.NoBody)
	req.Header.Set("Origin", "https://anywhere")
	w = httptest.NewRecorder()
	r2.ServeHTTP(w, req)
	if w.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Errorf("wildcard should allow any origin")
	}
}

func TestCORSNeverSharesCredentialsWithWildcard(t *testing.T) {
	handler := CORS(&CORSConfig{AllowedOrigins: []string{"*"}, AllowCredentials: true})(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	req := httptest.NewRequest(http.MethodGet, "/", http.NoBody)
	req.Header.Set("Origin", "https://evil.example")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if got := w.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Errorf("Allow-Origin = %q, want none", got)
	}
	if w.Header().Get("Access-Control-Allow-Credentials") != "" {
		t.Error("credentials must not be allowed")
	}
}

func TestCORSVariesByOrigin(t *testing.T) {
	handler := CORS(&CORSConfig{AllowedOrigins: []string{"https://app.example"}})(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	for _, origin := range []string{"", "https://app.example", "https://other.example"} {
		req := httptest.NewRequest(http.MethodGet, "/", http.NoBody)
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if got := w.Header().Get("Vary"); got != "Origin" {
			t.Errorf("origin %q: Vary = %q, want Origin", origin, got)
		}
	}
}

// ─────────────────────────────────────────────────────────────────────────────
// requestid.go
// ─────────────────────────────────────────────────────────────────────────────
