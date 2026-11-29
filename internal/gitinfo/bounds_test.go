//go:build !js && !wasip1

package gitinfo

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/format/index"
	"github.com/go-slides/slides/diag"
)

// set lowers (or raises) a bound for one test.
func set[T any](t *testing.T, p *T, v T) {
	t.Helper()
	old := *p
	*p = v
	t.Cleanup(func() { *p = old })
}

func (f *fixture) ok(verb string) any {
	f.t.Helper()
	got, err := f.get(verb)
	if err != nil {
		f.t.Fatalf("git %q: %v", verb, err)
	}
	return got
}

func (f *fixture) limit(verb string) {
	f.t.Helper()
	f.wantCode("git.limit", verb)
}

func (f *fixture) gitPath(p ...string) string {
	return filepath.Join(append([]string{f.dir, ".git"}, p...)...)
}

// header builds an index header with n entries and a file of size bytes.
func header(version, n uint32, size int) []byte {
	b := make([]byte, size)
	copy(b, "DIRC")
	binary.BigEndian.PutUint32(b[4:], version)
	binary.BigEndian.PutUint32(b[8:], n)
	return b
}

func TestIndexHeaderBounds(t *testing.T) {
	if err := checkIndexHeader(header(2, 0, 32)); err != nil {
		t.Fatal(err)
	}
	// the size of the file: equal passes, one more is refused
	set(t, &MaxIndexBytes, 40)
	if err := checkIndexHeader(header(2, 0, 40)); err != nil {
		t.Fatal(err)
	}
	if err := checkIndexHeader(header(2, 0, 41)); diag.CodeOf(err) != "git.limit" {
		t.Fatalf("41 bytes: %v", err)
	}
	MaxIndexBytes = 1 << 20
	// the number of entries
	set(t, &MaxEntries, 2)
	if err := checkIndexHeader(header(2, 2, 200)); err != nil {
		t.Fatal(err)
	}
	if err := checkIndexHeader(header(2, 3, 200)); diag.CodeOf(err) != "git.limit" {
		t.Fatalf("3 entries: %v", err)
	}
	MaxEntries = 1000
	// a count the file is too short to hold (63 bytes the least per entry)
	if err := checkIndexHeader(header(2, 1, 63)); err != nil {
		t.Fatal(err)
	}
	if err := checkIndexHeader(header(2, 1, 62)); diag.CodeOf(err) != "git.unreadable" {
		t.Fatalf("62 bytes for one entry: %v", err)
	}
	if err := checkIndexHeader(header(2, 3, 188)); diag.CodeOf(err) != "git.unreadable" {
		t.Fatalf("188 bytes for three entries: %v", err)
	}
	if err := checkIndexHeader(header(2, 3, 189)); err != nil {
		t.Fatal(err)
	}
	// the magic, the version, the minimum size
	bad := header(2, 0, 32)
	copy(bad, "DIRX")
	for name, b := range map[string][]byte{"magic": bad, "version 1": header(1, 0, 32), "version 5": header(5, 0, 32), "short": header(2, 0, 31)} {
		if err := checkIndexHeader(b); diag.CodeOf(err) != "git.unreadable" {
			t.Fatalf("%s: %v", name, err)
		}
	}
	for _, v := range []uint32{2, 3, 4} {
		if err := checkIndexHeader(header(v, 0, 32)); err != nil {
			t.Fatalf("version %d: %v", v, err)
		}
	}
}

func TestSafePath(t *testing.T) {
	for name, want := range map[string]bool{
		"a": true, "a/b.txt": true, ".gitignore": true, ".github/x": true, "a.git/b": true, "..a": true,
		"": false, "/abs": false, "a//b": false, "a/": false, "./a": false, "a/./b": false, "a/../b": false,
		"..": false, ".git/x": false, "a/.GIT/b": false, "a/.Git": false, "a\\b": false, "a\x00b": false,
	} {
		if got := safePath(name); got != want {
			t.Errorf("safePath(%q) = %v, want %v", name, got, want)
		}
	}
}

func TestBestTag(t *testing.T) {
	t0 := time.Unix(1000, 0)
	cases := []struct {
		name string
		in   []tagInfo
		want string
	}{
		{"annotated before lightweight", []tagInfo{{name: "a"}, {name: "z", annotated: true}}, "z"},
		{"annotated before lightweight, reversed", []tagInfo{{name: "z", annotated: true}, {name: "a"}}, "z"},
		{"the later tagger date", []tagInfo{{name: "a", annotated: true, when: t0}, {name: "z", annotated: true, when: t0.Add(time.Second)}}, "z"},
		{"the later tagger date, reversed", []tagInfo{{name: "z", annotated: true, when: t0.Add(time.Second)}, {name: "a", annotated: true, when: t0}}, "z"},
		{"the name", []tagInfo{{name: "b"}, {name: "a"}}, "a"},
		{"the name, reversed", []tagInfo{{name: "a"}, {name: "b"}}, "a"},
	}
	for _, c := range cases {
		if got := bestTag(c.in).name; got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
}

func TestLimitMessages(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := limitErr(ctx)
	if diag.CodeOf(err) != "git.limit" || !strings.Contains(err.Error(), "cancelled") {
		t.Fatalf("cancel: %v", err)
	}
	ctx2, cancel2 := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel2()
	err = limitErr(ctx2)
	if diag.CodeOf(err) != "git.limit" || !strings.Contains(err.Error(), "longer than the deadline") {
		t.Fatalf("deadline: %v", err)
	}
	if limitErr(context.Background()) != nil {
		t.Fatal("a live context is a limit")
	}
}

func TestObjectSizeBound(t *testing.T) {
	f := newFixture(t)
	h := f.commit(map[string]string{"a": "a"})
	f.tag("v1.0.0", h, false)
	o, err := f.r.Storer.EncodedObject(plumbing.CommitObject, h)
	if err != nil {
		t.Fatal(err)
	}
	set(t, &MaxObjectBytes, o.Size())
	f.ok("describe")
	MaxObjectBytes = o.Size() - 1
	f.limit("describe")
}

func TestTagCountBound(t *testing.T) {
	f := newFixture(t)
	h := f.commit(map[string]string{"a": "a"})
	f.tag("v1.0.0", h, false)
	f.tag("v1.0.1", h, false)
	set(t, &MaxTags, 2)
	f.ok("tag")
	MaxTags = 1
	f.limit("tag")
}

func TestCommitWalkBound(t *testing.T) {
	f := newFixture(t)
	h := f.commit(map[string]string{"a": "1"})
	f.tag("v1.0.0", h, false)
	f.commit(map[string]string{"a": "2"})
	f.commit(map[string]string{"a": "3"})
	set(t, &MaxCommits, 3)
	if got := f.ok("describe"); !strings.HasPrefix(fmt.Sprint(got), "v1.0.0-2-g") {
		t.Fatalf("describe = %v", got)
	}
	MaxCommits = 2
	f.limit("describe")
}

// With more tagged ancestors than candidates, the most recent commits are the
// ones weighed, as in git.
func TestCandidateOrder(t *testing.T) {
	f := newFixture(t)
	a := f.commit(map[string]string{"a": "1"})
	f.tag("v1.0.0", a, false)
	b := f.commit(map[string]string{"a": "2"})
	f.tag("v2.0.0", b, false)
	f.commit(map[string]string{"a": "3"})
	set(t, &MaxCandidates, 1)
	if got := f.ok("describe"); !strings.HasPrefix(fmt.Sprint(got), "v2.0.0-1-g") {
		t.Fatalf("describe = %v", got)
	}
	MaxCandidates = 2
	if got := f.ok("describe"); !strings.HasPrefix(fmt.Sprint(got), "v2.0.0-1-g") {
		t.Fatalf("describe = %v", got)
	}
}

func TestNoTagMessages(t *testing.T) {
	f := newFixture(t)
	a := f.commit(map[string]string{"a": "1"})
	_, err := f.get("describe")
	if diag.CodeOf(err) != "git.notag" || !strings.Contains(err.Error(), "has no tag") {
		t.Fatalf("no tag: %v", err)
	}
	_, err = f.get("tag")
	if diag.CodeOf(err) != "git.notag" {
		t.Fatalf("tag: %v", err)
	}
	f.tag("v1.0.0", a, false)
	f.want("tag", "v1.0.0")
}

func TestUnreachableTag(t *testing.T) {
	f := newFixture(t)
	a := f.commit(map[string]string{"a": "1"})
	b := f.commit(map[string]string{"a": "2"})
	f.tag("v1.0.0", b, false)
	if err := f.w.Reset(&git.ResetOptions{Commit: a, Mode: git.HardReset}); err != nil {
		t.Fatal(err)
	}
	_, err := f.get("describe")
	if diag.CodeOf(err) != "git.notag" || !strings.Contains(err.Error(), "reachable") {
		t.Fatalf("unreachable tag: %v", err)
	}
	_, err = f.get("tag")
	if diag.CodeOf(err) != "git.notag" {
		t.Fatalf("tag: %v", err)
	}
}

func TestTreeBounds(t *testing.T) {
	f := newFixture(t)
	f.commit(map[string]string{"a": "1", "b": "2", "d1/d2/c": "3"})
	f.tag("v1.0.0", f.mustHead(), false)
	// the depth of the HEAD tree: d1/d2 holds c
	set(t, &MaxTreeDepth, 2)
	f.ok("dirty")
	MaxTreeDepth = 1
	f.limit("dirty")
	MaxTreeDepth = 256
	// the number of paths of the HEAD tree, the index holding fewer
	if _, err := f.w.Remove("a"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.w.Remove("b"); err != nil {
		t.Fatal(err)
	}
	set(t, &MaxEntries, 3)
	if got := f.ok("dirty"); got != true {
		t.Fatalf("staged deletions: dirty = %v", got)
	}
	MaxEntries = 2
	f.limit("dirty")
}

func (f *fixture) mustHead() plumbing.Hash {
	f.t.Helper()
	ref, err := f.r.Head()
	if err != nil {
		f.t.Fatal(err)
	}
	return ref.Hash()
}

func TestHashBound(t *testing.T) {
	f := newFixture(t)
	f.commit(map[string]string{"a": "12345", "b": "67890"})
	// a fresh index makes every entry racily clean, so each file is hashed
	set(t, &MaxHashBytes, 10)
	if got := f.ok("dirty"); got != false {
		t.Fatalf("dirty = %v", got)
	}
	MaxHashBytes = 9 // each file fits, both together do not
	f.limit("dirty")
	MaxHashBytes = 4 // one file does not
	f.limit("dirty")
}

func (f *fixture) rewriteIndex(edit func(*index.Index)) {
	f.t.Helper()
	b, err := os.ReadFile(f.gitPath("index"))
	if err != nil {
		f.t.Fatal(err)
	}
	idx := &index.Index{}
	if err := index.NewDecoder(bytes.NewReader(b)).Decode(idx); err != nil {
		f.t.Fatal(err)
	}
	edit(idx)
	var out bytes.Buffer
	if err := index.NewEncoder(&out).Encode(idx); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(f.gitPath("index"), out.Bytes(), 0o644); err != nil {
		f.t.Fatal(err)
	}
}

func TestIndexEntryKinds(t *testing.T) {
	setup := func() *fixture {
		f := newFixture(t)
		f.commit(map[string]string{"a": "1"})
		f.want("dirty", false)
		return f
	}
	f := setup()
	f.rewriteIndex(func(i *index.Index) { i.Entries[0].Stage = 2 })
	f.want("dirty", true) // a path in conflict

	f = setup()
	f.rewriteIndex(func(i *index.Index) { i.Version = 3; i.Entries[0].IntentToAdd = true })
	f.want("dirty", true) // git add -N

	f = setup()
	f.rewriteIndex(func(i *index.Index) { i.Entries[0].Name = "../x" })
	f.wantCode("git.unreadable", "dirty")
}

func TestStagedDeletionAndMissingIndex(t *testing.T) {
	f := newFixture(t)
	f.commit(map[string]string{"a": "1", "b": "2"})
	f.rewriteIndex(func(i *index.Index) { i.Entries = i.Entries[:1] })
	f.want("dirty", true) // HEAD holds a path the index does not

	// an absent index is an empty one
	if err := os.Remove(f.gitPath("index")); err != nil {
		t.Fatal(err)
	}
	f.want("dirty", true)
	g := newFixture(t)
	g.want("dirty", false)
}

func TestBareRepository(t *testing.T) {
	f := newFixture(t)
	f.commit(map[string]string{"a": "1"})
	g, err := openRepo(f.dir)
	if err != nil {
		t.Fatal(err)
	}
	g.root = ""
	err = safely(func() error { _, err := g.dirty(context.Background()); return err })
	if diag.CodeOf(err) != "git.norepo" || !strings.Contains(err.Error(), "no worktree") {
		t.Fatalf("bare: %v", err)
	}
	g, _ = openRepo(f.dir)
	g.root = filepath.Join(f.dir, "gone")
	err = safely(func() error { _, err := g.dirty(context.Background()); return err })
	wantErr(t, err, "git.unreadable", "opening the worktree")
}

func TestUnbornHeadStaged(t *testing.T) {
	f := newFixture(t)
	f.want("dirty", false)
	f.write("a", "1")
	if _, err := f.w.Add("a"); err != nil {
		t.Fatal(err)
	}
	f.want("dirty", true)
}

func TestDamagedRepository(t *testing.T) {
	t.Run("HEAD", func(t *testing.T) {
		f := newFixture(t)
		f.commit(map[string]string{"a": "1"})
		if err := os.WriteFile(f.gitPath("HEAD"), []byte("garbage\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		for _, v := range []string{"commit", "tag", "describe", "dirty"} {
			f.wantCode("git.unreadable", v)
		}
	})
	t.Run("the HEAD commit is gone", func(t *testing.T) {
		f := newFixture(t)
		a := f.commit(map[string]string{"a": "1"})
		f.tag("v1.0.0", a, false)
		h := f.commit(map[string]string{"a": "2"})
		rm(t, f, h)
		f.wantMsg("git.unreadable", "describe", "reading a commit")
		f.wantMsg("git.unreadable", "dirty", "reading HEAD")
	})
	t.Run("the HEAD tree is gone", func(t *testing.T) {
		f := newFixture(t)
		h := f.commit(map[string]string{"a": "1"})
		c, err := f.r.CommitObject(h)
		if err != nil {
			t.Fatal(err)
		}
		rm(t, f, c.TreeHash)
		f.wantMsg("git.unreadable", "dirty", "reading the HEAD tree")
	})
	t.Run("a tag of a missing object is no tag", func(t *testing.T) {
		f := newFixture(t)
		a := f.commit(map[string]string{"a": "1"})
		f.tag("v1.0.0", a, false)
		rm(t, f, a)
		if _, err := f.get("tag"); diag.CodeOf(err) != "git.notag" {
			t.Fatalf("tag: %v", err)
		}
	})
	t.Run("an index that is a directory", func(t *testing.T) {
		f := newFixture(t)
		f.tag("v1.0.0", f.commit(map[string]string{"a": "1"}), false)
		if err := os.Remove(f.gitPath("index")); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(f.gitPath("index"), 0o755); err != nil {
			t.Fatal(err)
		}
		f.wantMsg("git.unreadable", "dirty", "reading the index")
		f.wantMsg("git.unreadable", "describe", "reading the index")
	})
	t.Run("an index that does not decode", func(t *testing.T) {
		f := newFixture(t)
		f.commit(map[string]string{"a": "1"})
		b := header(2, 1, 100)
		if err := os.WriteFile(f.gitPath("index"), b, 0o644); err != nil {
			t.Fatal(err)
		}
		f.wantMsg("git.unreadable", "dirty", "decoding the index")
	})
	t.Run(".git that is not a repository", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, ".git"), []byte("gitdir: /nonexistent/nowhere\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		_, err := Lookup(context.Background(), dir, "commit", nil)
		if diag.CodeOf(err) != "git.unreadable" && diag.CodeOf(err) != "git.norepo" {
			t.Fatalf("%v", err)
		}
	})
}

// rm deletes a loose object.
func rm(t *testing.T, f *fixture, h plumbing.Hash) {
	t.Helper()
	s := h.String()
	if err := os.Remove(f.gitPath("objects", s[:2], s[2:])); err != nil {
		t.Fatal(err)
	}
}
