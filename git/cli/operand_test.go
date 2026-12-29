package cli

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	apperrors "github.com/kbukum/gokit/errors"
	"github.com/kbukum/gokit/git/internal/model"
)

func TestRevisionsAreNeverParsedAsOptions(t *testing.T) {
	t.Parallel()

	cases := map[string]func(b *Backend, marker string) error{
		"show":        func(b *Backend, m string) error { _, err := b.Show("--output=" + m); return err },
		"describe":    func(b *Backend, _ string) error { _, err := b.Describe("--all"); return err },
		"rev-parse":   func(b *Backend, _ string) error { _, err := b.RevParse("--git-dir"); return err },
		"merge":       func(b *Backend, _ string) error { return b.Merge("--no-verify") },
		"rebase":      func(b *Backend, m string) error { return b.Rebase("--exec=touch " + m) },
		"cherry-pick": func(b *Backend, _ string) error { return b.CherryPick("-n") },
		"reset":       func(b *Backend, _ string) error { return b.Reset("--hard", model.ResetSoft) },
		"checkout":    func(b *Backend, _ string) error { return b.Checkout("-f") },
	}
	for name, call := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := initTestRepo(t)
			runGit(t, dir, "commit", "--allow-empty", "-m", "second")
			marker := filepath.Join(t.TempDir(), "marker")

			err := call(New(dir, nil), marker)

			var appErr *apperrors.AppError
			if !errors.As(err, &appErr) || appErr.Code != apperrors.ErrCodeInvalidInput {
				t.Errorf("error = %v, want invalid input", err)
			}
			if _, statErr := os.Stat(marker); !errors.Is(statErr, os.ErrNotExist) {
				t.Errorf("injected option ran: %v", statErr)
			}
		})
	}
}

func TestGrepTreatsPatternAsPattern(t *testing.T) {
	t.Parallel()

	dir := initTestRepo(t)
	writeFile(t, dir, "flags.txt", "-O is not an option here\n")
	runGit(t, dir, "add", "flags.txt")

	matches, err := New(dir, nil).Grep("-O", "flags.txt")
	if err != nil {
		t.Fatalf("Grep() error: %v", err)
	}
	if len(matches) != 1 || matches[0].Path != "flags.txt" {
		t.Fatalf("Grep() = %+v", matches)
	}
}
