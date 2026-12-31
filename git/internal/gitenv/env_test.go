package gitenv

import (
	"os/exec"
	"slices"
	"strings"
	"testing"
)

func TestIsolatedCoversGitsOwnList(t *testing.T) {
	out, err := exec.Command("git", "rev-parse", "--local-env-vars").Output()
	if err != nil {
		t.Fatal(err)
	}
	local := strings.Fields(string(out))
	for _, name := range local {
		t.Setenv(name, "set")
	}
	for _, kv := range Isolated() {
		if name, _, _ := strings.Cut(kv, "="); slices.Contains(local, name) {
			t.Errorf("Isolated() kept %s", name)
		}
	}
}
