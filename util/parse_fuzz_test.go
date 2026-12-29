package util

import (
	"strconv"
	"testing"
)

func FuzzParseBytes(f *testing.F) {
	for _, seed := range []string{"1.5 KiB", "10mb", "0", "18446744073709551615", "16384pib", "-1", "1..2k"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, s string) {
		n, err := ParseBytes(s)
		if err != nil {
			return
		}
		if again, err := ParseBytes(strconv.FormatUint(n, 10) + " B"); err != nil || again != n {
			t.Fatalf("ParseBytes(%q) = %d, reparsed %d, %v", s, n, again, err)
		}
	})
}

func FuzzParseDuration(f *testing.F) {
	for _, seed := range []string{"1.5h", "250ms", "3 days", "9223372036854775807ns", "1e9s", "-1s"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, s string) {
		d, ok := ParseDuration(s)
		if !ok {
			return
		}
		if d < 0 {
			t.Fatalf("ParseDuration(%q) = %v, want non-negative", s, d)
		}
		if again, ok := ParseDuration(strconv.FormatInt(int64(d), 10) + "ns"); !ok || again != d {
			t.Fatalf("ParseDuration(%q) = %v, reparsed %v, %v", s, d, again, ok)
		}
	})
}
