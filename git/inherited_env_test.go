package git_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/kbukum/gokit/git/cli"
)

func TestInheritedRepositoryVarsDoNotRedirectGit(t *testing.T) {
	sentinel := initTestRepo(t)
	gitDir := filepath.Join(sentinel, ".git")
	state := func() string {
		config, err := os.ReadFile(filepath.Join(gitDir, "config"))
		if err != nil {
			t.Fatal(err)
		}
		return string(config) + revParse(t, sentinel, "HEAD") + runGit(t, sentinel, "ls-files", "--stage")
	}
	before := state()

	// What git exports to a hook in a linked worktree.
	t.Setenv("GIT_DIR", gitDir)
	t.Setenv("GIT_WORK_TREE", sentinel)
	t.Setenv("GIT_INDEX_FILE", filepath.Join(gitDir, "index"))

	dir := initTestRepo(t)
	writeFile(t, dir, "notes.txt", "notes")
	backend := cli.New(dir, nil)
	for _, args := range [][]string{
		{"add", "notes.txt"},
		{"commit", "-m", "backend commit"},
		{"config", "user.name", "Backend"},
	} {
		if _, err := backend.Exec(args...); err != nil {
			t.Fatalf("Exec(%v): %v", args, err)
		}
	}

	if got := stringTrimSpace(runGit(t, dir, "log", "-1", "--format=%s")); got != "backend commit" {
		t.Errorf("target repository HEAD = %q, want the backend commit", got)
	}
	if after := state(); after != before {
		t.Errorf("sentinel repository changed:\nbefore %s\nafter  %s", before, after)
	}
}
