package security_test

import (
	"errors"
	"net/http"
	"net/url"
	"testing"

	"github.com/kbukum/gokit/security"
)

func TestSameOriginRedirect(t *testing.T) {
	t.Parallel()
	request := func(raw string) *http.Request {
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		return &http.Request{URL: u}
	}
	first := request("https://api.example/v1")
	cases := map[string]bool{
		"https://api.example/v2":     true,
		"https://API.example:443/v2": true,
		"https://evil.example/v1":    false,
		"https://sub.api.example/v1": false,
		"http://api.example/v1":      false,
		"https://api.example:8443/":  false,
	}
	for target, allowed := range cases {
		err := security.SameOriginRedirect(request(target), []*http.Request{first})
		if allowed != (err == nil) || (!allowed && !errors.Is(err, security.ErrCrossOriginRedirect)) {
			t.Errorf("redirect to %s: error = %v, allowed = %t", target, err, allowed)
		}
	}
	// Leaving and coming back is still a cross-origin chain.
	via := []*http.Request{first, request("https://evil.example/")}
	if err := security.SameOriginRedirect(request("https://api.example/x"), via); !errors.Is(err, security.ErrCrossOriginRedirect) {
		t.Errorf("round trip through another origin: error = %v", err)
	}
}
