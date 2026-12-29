package encryption

import (
	"errors"
	"strings"
	"testing"

	apperrors "github.com/kbukum/gokit/errors"
)

func TestConstructorsRejectEmptyAndShortPassphrases(t *testing.T) {
	t.Parallel()
	constructors := map[string]func(string) (Encryptor, error){
		"aes":     func(key string) (Encryptor, error) { return NewService(key) },
		"chacha":  func(key string) (Encryptor, error) { return NewChaCha20(key) },
		"generic": func(key string) (Encryptor, error) { return New(key) },
	}
	for name, construct := range constructors {
		for _, key := range []string{"", strings.Repeat("k", minPassphrase-1)} {
			enc, err := construct(key)
			var appErr *apperrors.AppError
			if !errors.As(err, &appErr) || appErr.Code != apperrors.ErrCodeInvalidInput {
				t.Errorf("%s(%d bytes) = %v, %v; want invalid input", name, len(key), enc, err)
			}
		}
		if _, err := construct(strings.Repeat("k", minPassphrase)); err != nil {
			t.Errorf("%s: minimum passphrase rejected: %v", name, err)
		}
	}
}
