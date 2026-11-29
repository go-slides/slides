//go:build !js && !wasip1

package gitinfo

import (
	"context"
	"errors"
	"fmt"
	"os"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/storer"
	"github.com/go-git/go-git/v5/storage/filesystem"
	"github.com/go-slides/slides/diag"
)

var errBoom = errors.New("boom")

// flaky is the repository's storage with failures on demand.
type flaky struct {
	*filesystem.Storage
	refErr  error
	iterErr error
	object  func(plumbing.ObjectType, plumbing.Hash) (plumbing.EncodedObject, error)
}

func (s *flaky) Reference(n plumbing.ReferenceName) (*plumbing.Reference, error) {
	if s.refErr != nil {
		return nil, s.refErr
	}
	return s.Storage.Reference(n)
}

func (s *flaky) IterReferences() (storer.ReferenceIter, error) {
	if s.iterErr != nil {
		return nil, s.iterErr
	}
	return s.Storage.IterReferences()
}

func (s *flaky) EncodedObject(t plumbing.ObjectType, h plumbing.Hash) (plumbing.EncodedObject, error) {
	if s.object != nil {
		return s.object(t, h)
	}
	return s.Storage.EncodedObject(t, h)
}

// flakyRepo opens the fixture's repository over a storage that fails as set.
func (f *fixture) flakyRepo(set func(*flaky)) *repo {
	f.t.Helper()
	g, err := openRepo(f.dir)
	if err != nil {
		f.t.Fatal(err)
	}
	fl := &flaky{Storage: g.dot}
	r, err := git.Open(fl, nil)
	if err != nil {
		f.t.Fatal(err)
	}
	set(fl)
	g.r, g.st = r, fl
	return g
}

func wantErr(t testing.TB, err error, code, msg string) {
	t.Helper()
	if diag.CodeOf(err) != code || err == nil || !strings.Contains(err.Error(), msg) {
		t.Fatalf("got %v (%s); want %s containing %q", err, diag.CodeOf(err), code, msg)
	}
}

func (f *fixture) wantMsg(code, verb, msg string) {
	f.t.Helper()
	_, err := f.get(verb)
	wantErr(f.t, err, code, msg)
}

func TestStorageFailures(t *testing.T) {
	f := newFixture(t)
	a := f.commit(map[string]string{"a": "1"})
	f.tag("v1.0.0", a, false)
	f.commit(map[string]string{"a": "2"})
	ctx := context.Background()

	g := f.flakyRepo(func(s *flaky) { s.refErr = errBoom })
	err := safely(func() error { _, err := g.head(); return err })
	wantErr(t, err, "git.unreadable", "reading HEAD")
	err = safely(func() error { _, err := g.dirty(ctx); return err })
	wantErr(t, err, "git.unreadable", "reading HEAD")

	g = f.flakyRepo(func(s *flaky) { s.iterErr = errBoom })
	err = safely(func() error { _, err := g.tags(ctx); return err })
	wantErr(t, err, "git.unreadable", "reading the tags")

	// a tag object that cannot be decoded
	g = f.flakyRepo(func(s *flaky) {
		s.object = func(t plumbing.ObjectType, h plumbing.Hash) (plumbing.EncodedObject, error) {
			o := s.Storage.NewEncodedObject()
			o.SetType(plumbing.TagObject)
			w, _ := o.Writer()
			_, _ = w.Write([]byte("object zz\n"))
			_ = w.Close()
			return o, nil
		}
	})
	err = safely(func() error { _, err := g.tags(ctx); return err })
	wantErr(t, err, "git.unreadable", "reading the tags")

	// any other failure of the object store is a damaged repository, and one of
	// the walk's commits that the repository does not hold ends a line
	g = f.flakyRepo(func(s *flaky) {
		s.object = func(plumbing.ObjectType, plumbing.Hash) (plumbing.EncodedObject, error) { return nil, errBoom }
	})
	err = safely(func() error { _, err := g.tags(ctx); return err })
	wantErr(t, err, "git.unreadable", "reading the tags")
	err = safely(func() error { _, err := g.describe(ctx); return err })
	wantErr(t, err, "git.unreadable", "reading")
}

// safely turns a panic into an error, so that a test fails by its assertion.
func safely(fn func() error) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("PANIC: %v", r)
		}
	}()
	return fn()
}

func TestShallowParentEndsTheWalk(t *testing.T) {
	f := newFixture(t)
	a := f.commit(map[string]string{"a": "1"})
	f.tag("v1.0.0", a, false)
	f.commit(map[string]string{"a": "2"})
	b := f.commit(map[string]string{"a": "3"})
	f.commit(map[string]string{"a": "4"})
	rm(t, f, b) // the middle of the line is not held: the walk stops there, no tag is reached
	f.wantMsg("git.notag", "describe", "reachable")
}

// tick is a context whose Err fails on one call only.
type tick struct {
	context.Context
	calls, failAt int
}

func (c *tick) Err() error {
	c.calls++
	if c.calls == c.failAt {
		return context.Canceled
	}
	return nil
}

// Every look at the deadline matters: failing any one of them, alone, ends the
// query with git.limit.
func TestEveryDeadlineLook(t *testing.T) {
	set(t, &checkEvery, 1)
	f := newFixture(t)
	a := f.commit(map[string]string{"a": "1", "d/b": "2", "d/e/c": "3"})
	f.tag("v1.0.0", a, false)
	f.tag("v1.0.1", a, true)
	f.commit(map[string]string{"a": "2"})
	h := f.commit(map[string]string{"a": "3"})
	for _, v := range []string{"describe", "dirty", "tag"} {
		if v == "tag" {
			f.tag("v2.0.0", h, false)
		}
		probe := &tick{Context: context.Background()}
		if _, err := Lookup(probe, f.dir, v, nil); err != nil {
			t.Fatalf("%s: %v", v, err)
		}
		if probe.calls < 3 {
			t.Fatalf("%s: only %d looks at the deadline", v, probe.calls)
		}
		for k := 1; k <= probe.calls; k++ {
			_, err := Lookup(&tick{Context: context.Background(), failAt: k}, f.dir, v, nil)
			if diag.CodeOf(err) != "git.limit" {
				t.Errorf("%s: look %d of %d failing gives %v", v, k, probe.calls, err)
			}
		}
	}
}

func TestUnreadableFiles(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("file permissions do not refuse this user")
	}
	f := newFixture(t)
	f.commit(map[string]string{"a": "1"})
	// a file that cannot be opened is not what the index holds
	if err := os.Chmod(f.dir+"/a", 0); err != nil {
		t.Fatal(err)
	}
	f.want("dirty", true)
	// an index that cannot be opened
	if err := os.Chmod(f.gitPath("index"), 0); err != nil {
		t.Fatal(err)
	}
	f.wantMsg("git.unreadable", "dirty", "opening the index")
}

func TestTagsOfManyReadsLookAtTheDeadline(t *testing.T) {
	f := newFixture(t)
	h := f.commit(map[string]string{"a": "1"})
	for i := 0; i < 70; i++ {
		f.tag("t"+strconv.Itoa(i), h, false)
	}
	ctx := &tick{Context: context.Background(), failAt: 1}
	_, err := Lookup(ctx, f.dir, "tag", nil)
	if diag.CodeOf(err) != "git.limit" {
		t.Fatalf("%v", err)
	}
}

func TestCorruptIndexMessages(t *testing.T) {
	f := newFixture(t)
	f.commit(map[string]string{"a": "1"})
	for msg, b := range map[string][]byte{
		"not a git index file": []byte("not an index at all, but long enough to pass 32 bytes"),
		"claims 100 entries":   append([]byte("DIRC\x00\x00\x00\x02\x00\x00\x00\x64"), make([]byte, 40)...),
	} {
		if err := os.WriteFile(f.gitPath("index"), b, 0o644); err != nil {
			t.Fatal(err)
		}
		f.wantMsg("git.unreadable", "dirty", msg)
	}
}

func TestFallbackNeverHidesAnAnswer(t *testing.T) {
	f := newFixture(t)
	h := f.commit(map[string]string{"a": "1"})
	f.tag("v1.0.0", h, false)
	got, err := f.get("tag", "none")
	if err != nil || got != "v1.0.0" {
		t.Fatalf("%v, %v", got, err)
	}
}
