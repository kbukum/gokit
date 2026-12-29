package server_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/kbukum/gokit/server"
)

func TestClientIPIgnoresForwardedHeadersUnlessProxyIsTrusted(t *testing.T) {
	cases := map[string]struct {
		trusted []string
		want    string
	}{
		"default":         {want: "203.0.113.9"},
		"trusted proxy":   {trusted: []string{"203.0.113.0/24"}, want: "198.51.100.1"},
		"untrusted proxy": {trusted: []string{"10.0.0.1"}, want: "203.0.113.9"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			cfg := newTestConfig()
			cfg.TrustedProxies = tc.trusted
			s := server.New(cfg, nil)
			var got string
			s.GinEngine().GET("/ip", func(c *gin.Context) { got = c.ClientIP() })
			req := httptest.NewRequest(http.MethodGet, "/ip", http.NoBody)
			req.RemoteAddr = "203.0.113.9:4000"
			req.Header.Set("X-Forwarded-For", "198.51.100.1")
			req.Header.Set("X-Real-IP", "198.51.100.2")
			s.Handler().ServeHTTP(httptest.NewRecorder(), req)
			if got != tc.want {
				t.Fatalf("ClientIP() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestConfigRejectsUnsafeCORSAndProxies(t *testing.T) {
	cases := map[string]func(*server.Config){
		"credentials with wildcard": func(c *server.Config) {
			c.CORS.AllowedOrigins = []string{"*"}
			c.CORS.AllowCredentials = true
		},
		"credentials without origins": func(c *server.Config) { c.CORS.AllowCredentials = true },
		"bad proxy":                   func(c *server.Config) { c.TrustedProxies = []string{"not-an-ip"} },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			cfg := &server.Config{}
			mutate(cfg)
			cfg.ApplyDefaults()
			if err := cfg.Validate(); err == nil {
				t.Fatal("Validate() = nil, want error")
			}
		})
	}
}
