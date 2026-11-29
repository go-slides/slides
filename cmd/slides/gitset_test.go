package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// --set git.describe=… and git.commit=… answer {{ git … }} in a directory that is
// no repository, as a build from a tarball is; a bad value is refused.
func TestSetGitOverrides(t *testing.T) {
	dir := t.TempDir()
	deck := filepath.Join(dir, "deck.md")
	src := "# T\n\nv: {{ git \"describe\" }} ({{ git \"commit\" }}) dirty={{ git \"dirty\" }}\n"
	if err := os.WriteFile(deck, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	out, _, err := run(t, "build", deck, "-o", "-", "--set", "git.describe=v9.9.9", "--set", "git.commit=abcdef0", "--set", "git.dirty=false")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "v: v9.9.9 (abcdef0) dirty=false") {
		t.Errorf("the override is not in the page: %.600s", out)
	}
	if _, _, err := run(t, "build", deck, "-o", "-", "--set", "git.describe=v9.9.9", "--set", "git.commit=abcdef0"); err == nil {
		t.Error("dirty, not overridden, read a repository that is not there")
	}
	for _, bad := range []string{"git.commit=zzzz", "git.dirty=1", "git.branch=main"} {
		if _, _, err := run(t, "build", deck, "-o", "-", "--set", bad); err == nil {
			t.Errorf("--set %s accepted", bad)
		}
	}
}
