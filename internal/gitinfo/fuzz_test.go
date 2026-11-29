//go:build !js && !wasip1

package gitinfo

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/go-slides/slides/diag"
)

// FuzzIndexHeader: whatever the bytes, the header check answers or refuses,
// and never accepts a count the file cannot hold.
func FuzzIndexHeader(f *testing.F) {
	f.Add([]byte("DIRC\x00\x00\x00\x02\x00\x00\x00\x00" + "01234567890123456789"))
	f.Add([]byte("DIRC\x00\x00\x00\x02\xff\xff\xff\xff" + "01234567890123456789"))
	f.Add([]byte("DIRX"))
	f.Fuzz(func(t *testing.T, b []byte) {
		if err := checkIndexHeader(b); err == nil {
			if len(b) < 32 || uint64(uint32(b[8])<<24|uint32(b[9])<<16|uint32(b[10])<<8|uint32(b[11]))*63 > uint64(len(b)) {
				t.Fatalf("accepted %q", b)
			}
		}
	})
}

// FuzzSafePath: an accepted path stays below the worktree.
func FuzzSafePath(f *testing.F) {
	for _, s := range []string{"a/b", "../a", "a/../b", ".git/config", "a/.GIT/x", "/etc/passwd", "a//b", "a\\b", ""} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if !safePath(s) {
			return
		}
		rel, err := filepath.Rel("/w", filepath.Join("/w", filepath.FromSlash(s)))
		if err != nil || rel == ".." || len(rel) > 2 && rel[:3] == "../" || filepath.IsAbs(s) {
			t.Fatalf("%q escapes", s)
		}
	})
}

// FuzzIndexFile: a repository whose .git/index is any bytes is answered or
// refused with a code, within the deadline, never a panic.
func FuzzIndexFile(f *testing.F) {
	f.Add([]byte("DIRC\x00\x00\x00\x02\x00\x00\x00\x01" + "garbage garbage garbage garbage garbage garbage garbage"))
	f.Add([]byte("DIRC\x00\x00\x00\x04\x00\x00\x00\x00" + "01234567890123456789"))
	dir := f.TempDir()
	setup := newFixtureAt(f, dir)
	h := setup.commit(map[string]string{"a.txt": "a"})
	setup.tag("v1.0.0", h, false)
	good, err := os.ReadFile(filepath.Join(dir, ".git", "index"))
	if err != nil {
		f.Fatal(err)
	}
	f.Add(good)
	f.Fuzz(func(t *testing.T, b []byte) {
		if err := os.WriteFile(filepath.Join(dir, ".git", "index"), b, 0o644); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, err := Lookup(ctx, dir, "dirty", nil)
		if err != nil && diag.CodeOf(err) == "" {
			t.Fatalf("uncoded error: %v", err)
		}
	})
}
