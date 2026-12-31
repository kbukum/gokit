package security

import (
	"errors"
	"net/http"
	"net/url"
	"strings"
)

// ErrCrossOriginRedirect reports a redirect refused so that credential headers and request bodies stay at the configured origin.
var ErrCrossOriginRedirect = errors.New("security: cross-origin redirect refused")

// maxSameOriginRedirects mirrors net/http's default redirect limit.
const maxSameOriginRedirects = 10

// SameOriginRedirect is an [http.Client] CheckRedirect that follows redirects only while every hop keeps the first request's scheme, host and port.
// Go drops only Authorization and Cookie across domains, so custom key headers would otherwise reach whatever server a redirect names.
func SameOriginRedirect(req *http.Request, via []*http.Request) error {
	if len(via) == 0 || len(via) >= maxSameOriginRedirects {
		return errors.New("security: stopped after too many redirects")
	}
	for _, hop := range via[1:] {
		if !SameOrigin(via[0].URL, hop.URL) {
			return ErrCrossOriginRedirect
		}
	}
	if !SameOrigin(via[0].URL, req.URL) {
		return ErrCrossOriginRedirect
	}
	return nil
}

// SameOrigin reports whether two URLs share scheme, host and port, treating a missing port as the scheme's default.
func SameOrigin(a, b *url.URL) bool {
	return a != nil && b != nil &&
		strings.EqualFold(a.Scheme, b.Scheme) &&
		strings.EqualFold(a.Hostname(), b.Hostname()) &&
		effectivePort(a) == effectivePort(b)
}

func effectivePort(u *url.URL) string {
	if port := u.Port(); port != "" {
		return port
	}
	switch strings.ToLower(u.Scheme) {
	case "https":
		return "443"
	case "http":
		return "80"
	default:
		return ""
	}
}
