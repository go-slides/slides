//go:build !js && !wasip1

package hclx

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing/object"
)

func tagged(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	r, err := git.PlainInit(dir, false)
	if err != nil {
		t.Fatal(err)
	}
	w, _ := r.Worktree()
	if err := os.WriteFile(filepath.Join(dir, "deck.hcl"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Add("deck.hcl"); err != nil {
		t.Fatal(err)
	}
	sig := &object.Signature{Name: "t", Email: "t@example.com", When: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	h, err := w.Commit("c", &git.CommitOptions{Author: sig, Committer: sig})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.CreateTag("v1.2.3", h, nil); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestGitFunction(t *testing.T) {
	dir := tagged(t)
	env := Env{BaseDir: dir}
	for src, want := range map[string]string{
		`git("describe")`:                       "v1.2.3",
		`git("tag")`:                            "v1.2.3",
		`"dirty=${git("dirty")}"`:               "dirty=false",
		`"${git("describe")}-${git("commit")}"`: "",
		`git("tag", "none")`:                    "v1.2.3",
	} {
		body, err := Parse([]byte("v = "+src+"\n"), "t.hcl", hclInitial())
		if err != nil {
			t.Fatal(err)
		}
		v, err := Eval(body.Attributes["v"], env.Context())
		if err != nil {
			t.Fatalf("%s: %v", src, err)
		}
		if got := v.AsString(); want != "" && got != want {
			t.Errorf("%s = %q, want %q", src, got, want)
		}
	}
	// no repository: an error naming the file and line, unless a fallback is given
	body, _ := Parse([]byte("a = 1\nv = git(\"tag\")\n"), "t.hcl", hclInitial())
	_, err := Eval(body.Attributes["v"], Env{BaseDir: t.TempDir()}.Context())
	if err == nil || !strings.Contains(err.Error(), "t.hcl:2") || !strings.Contains(err.Error(), "git") {
		t.Fatalf("outside a repository: %v", err)
	}
	body, _ = Parse([]byte("v = git(\"tag\", \"dev\")\n"), "t.hcl", hclInitial())
	v, err := Eval(body.Attributes["v"], Env{BaseDir: t.TempDir()}.Context())
	if err != nil || v.AsString() != "dev" {
		t.Fatalf("fallback: %v, %v", v, err)
	}
	body, _ = Parse([]byte("v = git(\"status\")\n"), "t.hcl", hclInitial())
	if _, err := Eval(body.Attributes["v"], env.Context()); err == nil || !strings.Contains(err.Error(), "unknown verb") {
		t.Fatalf("verb: %v", err)
	}
}
