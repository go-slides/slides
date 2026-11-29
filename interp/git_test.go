//go:build !js && !wasip1

package interp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-slides/slides/diag"
)

func repoWithTag(t *testing.T, tag string) (dir string, w *git.Worktree) {
	t.Helper()
	dir = t.TempDir()
	r, err := git.PlainInit(dir, false)
	if err != nil {
		t.Fatal(err)
	}
	w, _ = r.Worktree()
	if err := os.WriteFile(filepath.Join(dir, "deck.md"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Add("deck.md"); err != nil {
		t.Fatal(err)
	}
	sig := &object.Signature{Name: "t", Email: "t@example.com", When: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	h, err := w.Commit("c", &git.CommitOptions{Author: sig, Committer: sig})
	if err != nil {
		t.Fatal(err)
	}
	if tag != "" {
		if _, err := r.CreateTag(tag, h, nil); err != nil {
			t.Fatal(err)
		}
	}
	return dir, w
}

func TestGitFunc(t *testing.T) {
	dir, _ := repoWithTag(t, "v1.0.0")
	opts := Options{BaseDir: dir, Name: filepath.Join(dir, "deck.md")}
	got, err := Expand(`{{ git "describe" }} {{ git "tag" }} {{ git "dirty" }} {{ len (git "commit") }}`, opts)
	if err != nil || got != "v1.0.0 v1.0.0 false 7" {
		t.Fatalf("%q, %v", got, err)
	}
	// the repository of the deck file, not of the working directory
	if wd, _ := os.Getwd(); strings.HasPrefix(wd, dir) {
		t.Fatal("the test runs inside its fixture")
	}
	// dirty shows in describe
	if err := os.WriteFile(filepath.Join(dir, "deck.md"), []byte("changed"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err = Expand(`{{ git "describe" }}|{{ if git "dirty" }}dirty{{ end }}`, opts)
	if err != nil || got != "v1.0.0-dirty|dirty" {
		t.Fatalf("%q, %v", got, err)
	}
}

// One expansion reads the repository once per question: the answer to the
// second ask is the first one's, though the repository changed in between, and a
// different fallback is a different question.
func TestGitFuncAnswersOnce(t *testing.T) {
	dir, _ := repoWithTag(t, "v1.0.0")
	opts := Options{BaseDir: dir}
	ask := gitFunc(opts, &limits{start: time.Now()})
	if v, err := ask("dirty"); err != nil || v != false {
		t.Fatalf("%v, %v", v, err)
	}
	if err := os.WriteFile(filepath.Join(dir, "deck.md"), []byte("changed"), 0o644); err != nil {
		t.Fatal(err)
	}
	if v, err := ask("dirty"); err != nil || v != false {
		t.Fatalf("the answer was read again: %v, %v", v, err)
	}
	if v, err := gitFunc(opts, &limits{start: time.Now()})("dirty"); err != nil || v != true {
		t.Fatalf("a new expansion: %v, %v", v, err)
	}
	if v, err := ask("tag", "none"); err != nil || v != "v1.0.0" {
		t.Fatalf("%v, %v", v, err)
	}
}

func TestGitFuncErrors(t *testing.T) {
	out := t.TempDir()
	name := filepath.Join(out, "deck.md")
	_, err := Expand("line one\n{{ git \"tag\" }}\n", Options{BaseDir: out, Name: name})
	if diag.CodeOf(err) != "git.norepo" || !strings.Contains(err.Error(), name+":2") {
		t.Fatalf("outside a repository: %v", err)
	}
	got, err := Expand(`{{ git "tag" "unreleased" }}`, Options{BaseDir: out, Name: name})
	if err != nil || got != "unreleased" {
		t.Fatalf("fallback: %q, %v", got, err)
	}
	dir, _ := repoWithTag(t, "")
	_, err = Expand(`{{ git "describe" }}`, Options{BaseDir: dir, Name: filepath.Join(dir, "deck.md")})
	if diag.CodeOf(err) != "git.notag" {
		t.Fatalf("untagged: %v", err)
	}
	_, err = Expand(`{{ git "status" }}`, Options{BaseDir: dir, Name: "d.md"})
	if diag.CodeOf(err) != "git.verb" {
		t.Fatalf("verb: %v", err)
	}
	// no file on disk
	_, err = Expand(`{{ git "tag" }}`, Options{})
	if diag.CodeOf(err) != "git.norepo" {
		t.Fatalf("no dir: %v", err)
	}
}

func TestGitFuncIncludeUsesItsOwnDirectory(t *testing.T) {
	dir, _ := repoWithTag(t, "v9.9.9")
	other := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "part.md"), []byte(`{{ git "tag" }}`), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := Expand(`{{ include "`+filepath.Join(dir, "part.md")+`" }}`, Options{BaseDir: other, Name: filepath.Join(other, "deck.md")})
	if err != nil || got != "v9.9.9" {
		t.Fatalf("%q, %v", got, err)
	}
}
