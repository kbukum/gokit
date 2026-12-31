package cli

import (
	"context"
	"strings"

	"github.com/kbukum/gokit/git/internal/giterr"
)

// operand rejects a caller value git could read as an option. Call sites also pass
// --end-of-options before it, so git treats it as a revision either way.
func operand(field, value string) error {
	if strings.HasPrefix(value, "-") {
		return giterr.InvalidArg(field, "must not start with '-'")
	}
	return nil
}

// runRevision runs git with value placed after --end-of-options, followed by rest.
func (b *Backend) runRevision(args []string, field, value string, rest ...string) ([]byte, error) {
	if err := operand(field, value); err != nil {
		return nil, err
	}
	full := append(append(append([]string(nil), args...), "--end-of-options", value), rest...)
	return b.run(context.Background(), full...)
}
