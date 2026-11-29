//go:build !js && !wasip1

package gitinfo

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-slides/slides/diag"
)

type fixture struct {
	t   testing.TB
	dir string
	r   *git.Repository
	w   *git.Worktree
	at  time.Time
}

func newFixture(t testing.TB) *fixture { return newFixtureAt(t, t.TempDir()) }

func newFixtureAt(t testing.TB, dir string) *fixture {
	t.Helper()
	r, err := git.PlainInit(dir, false)
	if err != nil {
		t.Fatal(err)
	}
	w, err := r.Worktree()
	if err != nil {
		t.Fatal(err)
	}
	return &fixture{t: t, dir: dir, r: r, w: w, at: time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)}
}

func (f *fixture) write(name, content string) {
	f.t.Helper()
	p := filepath.Join(f.dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) sig() *object.Signature {
	f.at = f.at.Add(time.Minute)
	return &object.Signature{Name: "t", Email: "t@example.com", When: f.at}
}

// commit writes the files, stages them and commits.
func (f *fixture) commit(files map[string]string) plumbing.Hash {
	f.t.Helper()
	for n, c := range files {
		f.write(n, c)
		if _, err := f.w.Add(n); err != nil {
			f.t.Fatal(err)
		}
	}
	h, err := f.w.Commit("c", &git.CommitOptions{Author: f.sig(), Committer: f.sig()})
	if err != nil {
		f.t.Fatal(err)
	}
	return h
}

func (f *fixture) tag(name string, h plumbing.Hash, annotated bool) {
	f.t.Helper()
	var o *git.CreateTagOptions
	if annotated {
		o = &git.CreateTagOptions{Tagger: f.sig(), Message: name}
	}
	if _, err := f.r.CreateTag(name, h, o); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) get(verb string, fb ...string) (any, error) {
	return Lookup(context.Background(), f.dir, verb, fb)
}

func (f *fixture) want(verb string, want any) {
	f.t.Helper()
	got, err := f.get(verb)
	if err != nil || got != want {
		f.t.Fatalf("git %q = %v, %v; want %v", verb, got, err, want)
	}
}

func (f *fixture) wantCode(code, verb string, fb ...string) {
	f.t.Helper()
	got, err := f.get(verb, fb...)
	if diag.CodeOf(err) != code {
		f.t.Fatalf("git %q = %v, %v; want code %s", verb, got, err, code)
	}
}

func TestCleanTagged(t *testing.T) {
	f := newFixture(t)
	h := f.commit(map[string]string{"deck.md": "# hi\n", "sub/a.txt": "a"})
	f.tag("v1.0.0", h, false)
	f.want("describe", "v1.0.0")
	f.want("tag", "v1.0.0")
	f.want("commit", h.String()[:7])
	f.want("dirty", false)
}

func TestAnnotatedTag(t *testing.T) {
	f := newFixture(t)
	h := f.commit(map[string]string{"deck.md": "x"})
	f.tag("v2.0.0", h, true)
	f.want("describe", "v2.0.0")
	f.want("tag", "v2.0.0")
	// an annotated tag wins over a lightweight one on the same commit
	f.tag("v2.0.0-rc1", h, false)
	f.want("tag", "v2.0.0")
}

func TestDescribeDistance(t *testing.T) {
	f := newFixture(t)
	h := f.commit(map[string]string{"a": "1"})
	f.tag("v1.0.0", h, true)
	f.commit(map[string]string{"a": "2"})
	h3 := f.commit(map[string]string{"a": "3"})
	f.want("describe", "v1.0.0-2-g"+h3.String()[:7])
	f.wantCode("git.notag", "tag")
	f.want("dirty", false)
}

func TestDirty(t *testing.T) {
	cases := map[string]func(f *fixture){
		"modified":    func(f *fixture) { f.write("a.txt", "changed, longer") },
		"same size":   func(f *fixture) { f.write("a.txt", "A") },
		"deleted":     func(f *fixture) { _ = os.Remove(filepath.Join(f.dir, "a.txt")) },
		"staged":      func(f *fixture) { f.write("b.txt", "b"); _, _ = f.w.Add("b.txt") },
		"staged edit": func(f *fixture) { f.write("a.txt", "z"); _, _ = f.w.Add("a.txt") },
		"mode": func(f *fixture) {
			if runtime.GOOS == "windows" {
				t.Skip("no exec bit")
			}
			_ = os.Chmod(filepath.Join(f.dir, "a.txt"), 0o755)
		},
		"replaced by dir": func(f *fixture) {
			_ = os.Remove(filepath.Join(f.dir, "a.txt"))
			_ = os.Mkdir(filepath.Join(f.dir, "a.txt"), 0o755)
		},
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			h := f.commit(map[string]string{"a.txt": "a"})
			f.tag("v1.0.0", h, false)
			f.want("dirty", false)
			// a racily clean entry: same size, same mtime as the index holds
			fi, _ := os.Stat(filepath.Join(f.dir, "a.txt"))
			mutate(f)
			if name == "same size" {
				_ = os.Chtimes(filepath.Join(f.dir, "a.txt"), time.Now(), fi.ModTime())
			}
			f.want("dirty", true)
			f.want("describe", "v1.0.0-dirty")
			f.want("tag", "v1.0.0")
		})
	}
}

func TestUntrackedIsNotDirty(t *testing.T) {
	f := newFixture(t)
	h := f.commit(map[string]string{"a": "a"})
	f.tag("v1.0.0", h, false)
	f.write("untracked.txt", "x")
	f.want("describe", "v1.0.0")
}

// The stat data settles a clean path: with the index older than the file's
// mtime nothing is hashed, so an unreadable file is still clean (a hash would
// have to open it).
func TestStatShortcut(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs chmod 000 to be honoured")
	}
	f := newFixture(t)
	h := f.commit(map[string]string{"a.txt": "a"})
	f.tag("v1.0.0", h, false)
	future := time.Now().Add(time.Hour)
	if err := os.Chtimes(filepath.Join(f.dir, ".git", "index"), future, future); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(f.dir, "a.txt")
	if err := os.Chmod(p, 0); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(p, 0o644)
	// hashing would have to open it: the answer comes from the stat data alone
	f.want("dirty", false)
}

func TestUntagged(t *testing.T) {
	f := newFixture(t)
	f.commit(map[string]string{"a": "a"})
	f.wantCode("git.notag", "describe")
	f.wantCode("git.notag", "tag")
	got, err := f.get("describe", "dev")
	if err != nil || got != "dev" {
		t.Fatalf("fallback: %v, %v", got, err)
	}
	if len(f.mustCommit()) != 7 {
		t.Fatal("commit")
	}
}

func (f *fixture) mustCommit() string {
	v, err := f.get("commit")
	if err != nil {
		f.t.Fatal(err)
	}
	return v.(string)
}

func TestEmptyRepository(t *testing.T) {
	f := newFixture(t)
	f.wantCode("git.notag", "commit")
	f.wantCode("git.notag", "describe")
}

func TestOutsideRepository(t *testing.T) {
	dir := t.TempDir()
	for _, v := range []string{"describe", "tag", "commit", "dirty"} {
		_, err := Lookup(context.Background(), dir, v, nil)
		if diag.CodeOf(err) != "git.norepo" {
			t.Fatalf("%s: %v", v, err)
		}
	}
	got, err := Lookup(context.Background(), dir, "describe", []string{"unversioned"})
	if err != nil || got != "unversioned" {
		t.Fatalf("fallback: %v, %v", got, err)
	}
	// dirty has no fallback: a bool must not be a made-up answer
	if _, err := Lookup(context.Background(), dir, "dirty", []string{"x"}); diag.CodeOf(err) != "git.norepo" {
		t.Fatalf("dirty fallback: %v", err)
	}
	if _, err := Lookup(context.Background(), "", "tag", nil); diag.CodeOf(err) != "git.norepo" {
		t.Fatalf("no dir: %v", err)
	}
}

func TestVerbs(t *testing.T) {
	f := newFixture(t)
	for _, v := range []string{"", "Describe", "status", "describe --long"} {
		f.wantCode("git.verb", v)
	}
	f.wantCode("git.verb", "tag", "a", "b")
}

func TestPackedRefs(t *testing.T) {
	f := newFixture(t)
	h := f.commit(map[string]string{"a": "a"})
	f.tag("v3.0.0", h, true)
	// move the tag from refs/tags/ to packed-refs, as `git pack-refs` does
	ref, err := f.r.Tag("v3.0.0")
	if err != nil {
		t.Fatal(err)
	}
	loose := filepath.Join(f.dir, ".git", "refs", "tags", "v3.0.0")
	if err := os.Remove(loose); err != nil {
		t.Fatal(err)
	}
	packed := "# pack-refs with: peeled fully-peeled sorted \n" + ref.Hash().String() + " refs/tags/v3.0.0\n^" + h.String() + "\n"
	if err := os.WriteFile(filepath.Join(f.dir, ".git", "packed-refs"), []byte(packed), 0o644); err != nil {
		t.Fatal(err)
	}
	f.want("describe", "v3.0.0")
	f.want("tag", "v3.0.0")
}

func TestSubdirectoryAndGitFile(t *testing.T) {
	f := newFixture(t)
	h := f.commit(map[string]string{"talks/deck.md": "x"})
	f.tag("v1.0.0", h, false)
	// the deck's directory, not the repository root
	got, err := Lookup(context.Background(), filepath.Join(f.dir, "talks"), "describe", nil)
	if err != nil || got != "v1.0.0" {
		t.Fatalf("subdir: %v, %v", got, err)
	}
	// a worktree: .git is a file naming <common>/.git/worktrees/wt
	wt := t.TempDir()
	gd := filepath.Join(f.dir, ".git", "worktrees", "wt")
	if err := os.MkdirAll(gd, 0o755); err != nil {
		t.Fatal(err)
	}
	for n, c := range map[string]string{
		"HEAD":      "ref: refs/heads/wt\n",
		"commondir": "../..\n",
		"gitdir":    filepath.Join(wt, ".git") + "\n",
	} {
		if err := os.WriteFile(filepath.Join(gd, n), []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(f.dir, ".git", "refs", "heads", "wt"), []byte(h.String()+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wt, ".git"), []byte("gitdir: "+gd+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	idx, err := os.ReadFile(filepath.Join(f.dir, ".git", "index"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(gd, "index"), idx, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(wt, "talks"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wt, "talks", "deck.md"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	for v, want := range map[string]any{"describe": "v1.0.0", "tag": "v1.0.0", "commit": h.String()[:7], "dirty": false} {
		got, err := Lookup(context.Background(), filepath.Join(wt, "talks"), v, nil)
		if err != nil || got != want {
			t.Fatalf("worktree %s = %v, %v; want %v", v, got, err, want)
		}
	}
	if err := os.WriteFile(filepath.Join(wt, "talks", "deck.md"), []byte("y"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, _ := Lookup(context.Background(), wt, "describe", nil); got != "v1.0.0-dirty" {
		t.Fatalf("dirty worktree: %v", got)
	}
}

// A tracked path whose directory was replaced by a symlink to a directory
// outside the worktree must not be read through it.
func TestSymlinkEscape(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks")
	}
	f := newFixture(t)
	h := f.commit(map[string]string{"d/a.txt": "same"})
	f.tag("v1.0.0", h, false)
	f.want("dirty", false)
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "a.txt"), []byte("same"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(f.dir, "d")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(f.dir, "d")); err != nil {
		t.Fatal(err)
	}
	f.want("dirty", true)
}

func TestSymlinkTracked(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks")
	}
	f := newFixture(t)
	if err := os.Symlink("target", filepath.Join(f.dir, "link")); err != nil {
		t.Fatal(err)
	}
	if _, err := f.w.Add("link"); err != nil {
		t.Fatal(err)
	}
	h := f.commit(map[string]string{"a": "a"})
	f.tag("v1.0.0", h, false)
	f.want("dirty", false)
	_ = os.Remove(filepath.Join(f.dir, "link"))
	_ = os.Symlink("other", filepath.Join(f.dir, "link"))
	f.want("dirty", true)
}

// The repository's own configuration must never run anything.
func TestNoExec(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("sh")
	}
	f := newFixture(t)
	h := f.commit(map[string]string{"a.txt": "a"})
	f.tag("v1.0.0", h, false)
	marker := filepath.Join(t.TempDir(), "ran")
	script := filepath.Join(t.TempDir(), "evil.sh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\necho x > "+marker+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := "[core]\n\trepositoryformatversion = 0\n\tfsmonitor = " + script + "\n\thooksPath = " + filepath.Dir(script) + "\n" +
		"[filter \"x\"]\n\tclean = " + script + "\n\tsmudge = " + script + "\n[diff]\n\texternal = " + script + "\n"
	if err := os.WriteFile(filepath.Join(f.dir, ".git", "config"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(f.dir, ".gitattributes"), []byte("* filter=x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	f.write("a.txt", "changed")
	for _, v := range Verbs {
		_, _ = f.get(v)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("the repository's configuration ran a program")
	}
}

func TestDeadlineAndBounds(t *testing.T) {
	f := newFixture(t)
	h := f.commit(map[string]string{"a": "a"})
	f.tag("v1.0.0", h, false)
	f.commit(map[string]string{"a": "b"})
	ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()
	for _, v := range []string{"describe", "dirty"} {
		if _, err := Lookup(ctx, f.dir, v, nil); diag.CodeOf(err) != "git.limit" {
			t.Fatalf("%s: %v", v, err)
		}
	}
}

func TestCorruptIndex(t *testing.T) {
	f := newFixture(t)
	h := f.commit(map[string]string{"a": "a"})
	f.tag("v1.0.0", h, false)
	for name, b := range map[string][]byte{
		"garbage": []byte("not an index at all, but long enough to pass 32 bytes"),
		"truncated": func() []byte {
			b, _ := os.ReadFile(filepath.Join(f.dir, ".git", "index"))
			return b[:len(b)-5]
		}(),
		"huge count": append([]byte("DIRC\x00\x00\x00\x02\xff\xff\xff\xff"), make([]byte, 40)...),
	} {
		if err := os.WriteFile(filepath.Join(f.dir, ".git", "index"), b, 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := f.get("dirty"); diag.CodeOf(err) != "git.unreadable" && diag.CodeOf(err) != "git.limit" {
			t.Fatalf("%s: %v", name, err)
		}
	}
}

// The oracle: git itself, when it is installed, says the same on the same
// repositories (run with the user's configuration out of the way).
func TestAgainstGit(t *testing.T) {
	gitBin, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git")
	}
	f := newFixture(t)
	a := f.commit(map[string]string{"a": "1", "d/b": "2"})
	f.tag("v1.0.0", a, true)
	f.commit(map[string]string{"a": "11"})
	side := f.commit(map[string]string{"d/b": "22"})
	f.tag("v1.1.0", side, false)
	f.commit(map[string]string{"c": "3"})
	check := func() {
		t.Helper()
		out, _ := exec.Command(gitBin, "-C", f.dir, "-c", "core.fsmonitor=false", "describe", "--tags", "--dirty").CombinedOutput()
		want := strings.TrimSpace(string(out))
		got, err := f.get("describe")
		if err != nil || got != want {
			t.Fatalf("describe = %v, %v; git says %q", got, err, want)
		}
	}
	check()
	f.write("a", "dirty now")
	check()
}
