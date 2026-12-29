package oidc_test

import (
	"testing"

	"github.com/kbukum/gokit/auth/oidc"
)

func FuzzParseIDTokenClaims(f *testing.F) {
	f.Add(makeUnsignedJWT(map[string]any{"sub": "1", "email": "a@example.com", "email_verified": "true"}))
	f.Add(makeUnsignedJWT(map[string]any{"email_verified": []any{true}}))
	f.Add("a.b.c")
	f.Add("..")
	f.Fuzz(func(t *testing.T, token string) {
		info, err := oidc.ParseIDTokenClaims(token)
		if (info == nil) == (err == nil) {
			t.Fatalf("ParseIDTokenClaims(%q) = %v, %v", token, info, err)
		}
	})
}
