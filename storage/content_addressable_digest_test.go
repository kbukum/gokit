package storage

import (
	"context"
	"errors"
	"strings"
	"testing"

	apperrors "github.com/kbukum/gokit/errors"
)

func TestContentAddressableStorageOnlyAcceptsDigests(t *testing.T) {
	t.Parallel()
	ms := newMockStorage()
	ms.data["sha256/../secrets/token"] = []byte("secret")
	cas := NewContentAddressableStorage(ms)
	ctx := context.Background()
	for _, hash := range []string{"", "../secrets/token", "deadbeef", strings.Repeat("A", 64), strings.Repeat("g", 64), strings.Repeat("a", 66)} {
		calls := map[string]error{
			"get":    func() error { _, err := cas.Get(ctx, hash); return err }(),
			"exists": func() error { _, err := cas.Exists(ctx, hash); return err }(),
			"delete": cas.Delete(ctx, hash),
			"url":    func() error { _, err := cas.URL(ctx, hash); return err }(),
		}
		for name, err := range calls {
			var appErr *apperrors.AppError
			if !errors.As(err, &appErr) || appErr.Code != apperrors.ErrCodeInvalidInput {
				t.Errorf("%s(%q) error = %v, want invalid input", name, hash, err)
			}
		}
	}
	if _, ok := ms.data["sha256/../secrets/token"]; !ok {
		t.Fatal("a path reached the backend")
	}
}
