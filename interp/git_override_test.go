//go:build !js && !wasip1

package interp

import (
	"path/filepath"
	"testing"
)

// --set git.<verb>=… answers {{ git "<verb>" }} without reading a repository:
// where there is none (a tarball, a CI job), and where there is one, whose
// answer it replaces for the verbs set only.
func TestGitFuncOverride(t *testing.T) {
	data := map[string]any{"git.describe": "v9.9.9", "git.commit": "abcdef0", "git.dirty": true}
	none := t.TempDir()
	got, err := Expand(`{{ git "describe" }} {{ git "commit" }} {{ git "dirty" }} {{ git "describe" "x" }}`,
		Options{BaseDir: none, Name: filepath.Join(none, "deck.md"), Data: data})
	if err != nil || got != "v9.9.9 abcdef0 true v9.9.9" {
		t.Fatalf("%q, %v", got, err)
	}
	// a tag is not overridden: it is read, and the repository's own
	dir, _ := repoWithTag(t, "v1.0.0")
	got, err = Expand(`{{ git "describe" }} {{ git "tag" }} {{ if git "dirty" }}dirty{{ end }}`,
		Options{BaseDir: dir, Name: filepath.Join(dir, "deck.md"), Data: data})
	if err != nil || got != "v9.9.9 v1.0.0 dirty" {
		t.Fatalf("%q, %v", got, err)
	}
	// the deck's own fallback idiom still lets the override win
	got, err = Expand(`{{ or (index . "git.describe") (git "describe") }}`, Options{BaseDir: none, Data: data})
	if err != nil || got != "v9.9.9" {
		t.Fatalf("%q, %v", got, err)
	}
}
