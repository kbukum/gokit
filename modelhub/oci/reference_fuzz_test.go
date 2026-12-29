package oci_test

import (
	"strings"
	"testing"

	"github.com/kbukum/gokit/modelhub/oci"
)

func FuzzParseReference(f *testing.F) {
	for _, seed := range []string{
		"ai/smollm2", "ai/smollm2:latest", "ai/smollm2@sha256:" + strings.Repeat("a", 64),
		"host:5000/repo", "a:b:c", "../x", "repo@sha256:short",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, s string) {
		ref, err := oci.ParseReference(s)
		if err != nil {
			return
		}
		if again, err := oci.ParseReference(ref.String()); err != nil || again != ref {
			t.Fatalf("ParseReference(%q) = %+v, reparsed %+v, %v", s, ref, again, err)
		}
	})
}
