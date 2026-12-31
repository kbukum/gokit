package gitenv

import (
	"os"
	"slices"
	"strings"
)

// RedirectVars are the variables that point git at another repository, index, object store or
// configuration file. Like git when it switches repositories, it keeps the `-c` settings
// carried by GIT_CONFIG_PARAMETERS and GIT_CONFIG_COUNT.
func RedirectVars() []string {
	return []string{
		"GIT_ALTERNATE_OBJECT_DIRECTORIES",
		"GIT_COMMON_DIR",
		"GIT_CONFIG",
		"GIT_DIR",
		"GIT_GRAFT_FILE",
		"GIT_IMPLICIT_WORK_TREE",
		"GIT_INDEX_FILE",
		"GIT_NO_REPLACE_OBJECTS",
		"GIT_OBJECT_DIRECTORY",
		"GIT_PREFIX",
		"GIT_REPLACE_REF_BASE",
		"GIT_SHALLOW_FILE",
		"GIT_WORK_TREE",
	}
}

// Isolated returns the process environment without any variable `git rev-parse --local-env-vars`
// lists, for fixtures that must act only on their own directory.
func Isolated() []string {
	drop := append(RedirectVars(), "GIT_CONFIG_PARAMETERS", "GIT_CONFIG_COUNT")
	return slices.DeleteFunc(os.Environ(), func(kv string) bool {
		name, _, _ := strings.Cut(kv, "=")
		return slices.Contains(drop, name)
	})
}
