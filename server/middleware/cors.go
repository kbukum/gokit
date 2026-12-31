package middleware

import (
	"net/http"
	"slices"
	"strings"

	"github.com/gin-gonic/gin"

	apperrors "github.com/kbukum/gokit/errors"
)

// CORSConfig holds CORS middleware configuration.
type CORSConfig struct {
	// AllowedOrigins lists exact origins, or "*" for any origin without credentials.
	AllowedOrigins []string `yaml:"allowed_origins" mapstructure:"allowed_origins"`
	AllowedMethods []string `yaml:"allowed_methods" mapstructure:"allowed_methods"`
	AllowedHeaders []string `yaml:"allowed_headers" mapstructure:"allowed_headers"`
	// AllowCredentials requires explicit AllowedOrigins.
	AllowCredentials bool `yaml:"allow_credentials" mapstructure:"allow_credentials"`
}

// Validate rejects credentialed CORS without explicit origins, which would let any site read authenticated responses.
func (c *CORSConfig) Validate() error {
	if c.AllowCredentials && (len(c.AllowedOrigins) == 0 || slices.Contains(c.AllowedOrigins, "*")) {
		return apperrors.InvalidInput("cors.allowed_origins", "allow_credentials requires explicit origins, not \"*\"")
	}
	return nil
}

// CORS returns middleware that sets CORS headers and handles OPTIONS preflight.
func CORS(cfg *CORSConfig) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			setCORSHeaders(w.Header(), r.Header.Get("Origin"), cfg)
			if r.Method == http.MethodOptions {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// GinCORS returns a Gin middleware for CORS.
// Prefer using CORS() at the server level via ApplyMiddleware() which covers all routes.
// Use this only when you need CORS on the Gin engine directly.
func GinCORS(cfg *CORSConfig) gin.HandlerFunc {
	return GinWrap(CORS(cfg))
}

// setCORSHeaders writes CORS response headers if the origin is allowed.
func setCORSHeaders(h http.Header, origin string, cfg *CORSConfig) {
	h.Add("Vary", "Origin")
	allowed := allowOrigin(origin, cfg)
	if allowed == "" {
		return
	}
	h.Set("Access-Control-Allow-Origin", allowed)
	if len(cfg.AllowedMethods) > 0 {
		h.Set("Access-Control-Allow-Methods", strings.Join(cfg.AllowedMethods, ", "))
	}
	if len(cfg.AllowedHeaders) > 0 {
		h.Set("Access-Control-Allow-Headers", strings.Join(cfg.AllowedHeaders, ", "))
	}
	if cfg.AllowCredentials {
		h.Set("Access-Control-Allow-Credentials", "true")
	}
}

// allowOrigin returns the Access-Control-Allow-Origin value, or "" to deny. A wildcard never applies with credentials.
func allowOrigin(origin string, cfg *CORSConfig) string {
	switch {
	case origin == "" || origin == "*":
		return ""
	case slices.Contains(cfg.AllowedOrigins, origin):
		return origin
	case !cfg.AllowCredentials && slices.Contains(cfg.AllowedOrigins, "*"):
		return "*"
	default:
		return ""
	}
}
