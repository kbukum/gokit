package gemini

import "testing"

func FuzzDialectJSONCodecs(f *testing.F) {
	for _, seed := range []string{
		`{"candidates":[{"content":{"parts":[{"text":"ok"}]},"finishReason":"STOP"}]}`,
		`{"candidates":[{"content":{"parts":[{"functionCall":{"name":"f","args":{}}}]}}]}`,
		`{"error":{"message":"boom"}}`,
		`{`,
	} {
		f.Add([]byte(seed))
	}
	d := &Dialect{}
	f.Fuzz(func(t *testing.T, data []byte) {
		if resp, err := d.ParseResponse(data); err == nil && resp == nil {
			t.Fatalf("ParseResponse(%q) returned neither response nor error", data)
		}
		_, _ = d.ParseStreamChunk(data)
	})
}
