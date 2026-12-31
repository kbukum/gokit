package rpc

import (
	"testing"
	"time"

	statuspb "google.golang.org/genproto/googleapis/rpc/status"
	"google.golang.org/protobuf/proto"

	apperrors "github.com/kbukum/gokit/errors"
)

func FuzzDecode(f *testing.F) {
	for _, original := range []*apperrors.AppError{
		apperrors.ServiceUnavailable("db").WithRetryAfter(time.Second),
		apperrors.InvalidInput("name", "required"),
	} {
		wire, err := Encode(original, "users")
		if err != nil {
			f.Fatal(err)
		}
		data, err := proto.Marshal(wire)
		if err != nil {
			f.Fatal(err)
		}
		f.Add(data)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		wire := &statuspb.Status{}
		if proto.Unmarshal(data, wire) != nil {
			return
		}
		decoded, err := Decode(wire, nil)
		if err != nil {
			return
		}
		if decoded == nil || int32(decoded.RPCCode) != wire.Code || decoded.RetryAfter < 0 {
			t.Fatalf("Decode(%v) = %+v", wire, decoded)
		}
	})
}
