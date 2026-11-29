//go:build !js && !wasip1

package gitinfo

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/format/index"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/storer"
	"github.com/go-git/go-git/v5/storage/filesystem"
	"github.com/go-slides/slides/diag"
)

// query answers one verb. The repository is opened with go-git, which reads
// the object database, the references and the index and executes nothing; the
// worktree is compared with the index here, below.
func query(ctx context.Context, dir, verb string) (any, error) {
	r, err := openRepo(dir)
	if err != nil {
		return nil, err
	}
	switch verb {
	case "commit":
		h, err := r.head()
		if err != nil {
			return nil, err
		}
		return short(h), nil
	case "tag":
		h, err := r.head()
		if err != nil {
			return nil, err
		}
		tags, err := r.tags(ctx)
		if err != nil {
			return nil, err
		}
		if t := tags[h]; len(t) > 0 {
			return bestTag(t).name, nil
		}
		return nil, errf("git.notag", "git %q: HEAD (%s) has no tag", verb, short(h))
	case "describe":
		s, err := r.describe(ctx)
		if err != nil {
			return nil, err
		}
		d, err := r.dirty(ctx)
		if err != nil {
			return nil, err
		}
		if d {
			s += "-dirty"
		}
		return s, nil
	default: // "dirty"
		return r.dirty(ctx)
	}
}

type repo struct {
	r    *git.Repository
	st   storer.EncodedObjectStorer
	dot  *filesystem.Storage
	root string // the worktree, "" for a bare repository
}

func openRepo(dir string) (*repo, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		abs = dir // no working directory to resolve against: open it as given
	}
	r, err := git.PlainOpenWithOptions(abs, &git.PlainOpenOptions{DetectDotGit: true, EnableDotGitCommonDir: true})
	if err != nil {
		if errors.Is(err, git.ErrRepositoryNotExists) {
			return nil, errf("git.norepo", "git: %s is not inside a git repository", abs)
		}
		return nil, errf("git.unreadable", "git: opening the repository of %s: %v", abs, err)
	}
	g := &repo{r: r, st: r.Storer}
	g.dot, _ = r.Storer.(*filesystem.Storage)
	if wt, err := r.Worktree(); err == nil {
		g.root = wt.Filesystem.Root()
	}
	return g, nil
}

func (g *repo) head() (plumbing.Hash, error) {
	ref, err := g.r.Head()
	if err != nil {
		if errors.Is(err, plumbing.ErrReferenceNotFound) {
			return plumbing.ZeroHash, errf("git.notag", "git: HEAD points at no commit yet")
		}
		return plumbing.ZeroHash, errf("git.unreadable", "git: reading HEAD: %v", err)
	}
	if ref.Hash().IsZero() {
		return plumbing.ZeroHash, errf("git.unreadable", "git: HEAD does not name a commit")
	}
	return ref.Hash(), nil
}

// object reads one object, refusing one whose declared size is past
// MaxObjectBytes before anything is inflated.
func (g *repo) object(t plumbing.ObjectType, h plumbing.Hash) (plumbing.EncodedObject, error) {
	o, err := g.st.EncodedObject(t, h)
	if err != nil {
		return nil, err
	}
	if o.Size() > MaxObjectBytes {
		return nil, errf("git.limit", "git: object %s is larger than %d bytes", h, MaxObjectBytes)
	}
	return o, nil
}

func (g *repo) commit(h plumbing.Hash) (*object.Commit, error) {
	o, err := g.object(plumbing.CommitObject, h)
	if err != nil {
		return nil, err
	}
	return object.DecodeCommit(g.st, o)
}

func (g *repo) tree(h plumbing.Hash) (*object.Tree, error) {
	o, err := g.object(plumbing.TreeObject, h)
	if err != nil {
		return nil, err
	}
	return object.DecodeTree(g.st, o)
}

// readErr is err, coded: a bound stays itself, anything else is a damaged
// repository.
func readErr(what string, err error) error {
	if diag.CodeOf(err) != "" {
		return err
	}
	return errf("git.unreadable", "git: reading %s: %v", what, err)
}

type tagInfo struct {
	name      string
	annotated bool
	when      time.Time
}

// bestTag is git's pick among tags naming one commit: an annotated tag before a
// lightweight one, the more recent tagger date, then the name.
func bestTag(t []tagInfo) tagInfo {
	sort.Slice(t, func(i, j int) bool {
		a, b := t[i], t[j]
		if a.annotated != b.annotated {
			return a.annotated
		}
		if !a.when.Equal(b.when) {
			return a.when.After(b.when)
		}
		return a.name < b.name
	})
	return t[0]
}

// tags maps a commit to the tags that name it, an annotated tag being followed
// (nested tags too, to a depth of 8) to the commit it points at; a tag of a
// tree or a blob names no commit and is left out.
func (g *repo) tags(ctx context.Context) (map[plumbing.Hash][]tagInfo, error) {
	it, err := g.r.Tags()
	if err != nil {
		return nil, readErr("the tags", err)
	}
	defer it.Close()
	out := map[plumbing.Hash][]tagInfo{}
	n := 0
	err = it.ForEach(func(ref *plumbing.Reference) error {
		if n++; n > MaxTags {
			return errf("git.limit", "git: more than %d tags", MaxTags)
		}
		if n%checkEvery == 0 {
			if err := limitErr(ctx); err != nil {
				return err
			}
		}
		h := ref.Hash()
		ti := tagInfo{name: ref.Name().Short()}
		for depth := 0; depth < 8; depth++ {
			o, err := g.object(plumbing.AnyObject, h)
			if err != nil {
				if errors.Is(err, plumbing.ErrObjectNotFound) {
					return nil // a tag of an object the repository does not hold
				}
				return err
			}
			switch o.Type() {
			case plumbing.CommitObject:
				out[h] = append(out[h], ti)
				return nil
			case plumbing.TagObject:
				t, err := object.DecodeTag(g.st, o)
				if err != nil {
					return err
				}
				if depth == 0 {
					ti.annotated, ti.when = true, t.Tagger.When
				}
				h = t.Target
			default:
				return nil
			}
		}
		return nil
	})
	if err != nil {
		return nil, readErr("the tags", err)
	}
	return out, nil
}

type node struct {
	parents []plumbing.Hash
	when    time.Time
}

// describe is `git describe --tags`: the tag nearest to HEAD, as
// <tag>-<commits since>-g<short sha>, or the tag alone when HEAD is tagged.
// Nearest is the fewest commits reachable from HEAD and not from the tag, among
// at most MaxCandidates tagged ancestors, the most recent first (git's own
// rule). The history is read in full up to MaxCommits.
func (g *repo) describe(ctx context.Context) (string, error) {
	head, err := g.head()
	if err != nil {
		return "", err
	}
	tags, err := g.tags(ctx)
	if err != nil {
		return "", err
	}
	if t := tags[head]; len(t) > 0 {
		return bestTag(t).name, nil
	}
	if len(tags) == 0 {
		return "", errf("git.notag", "git describe: the repository has no tag")
	}
	// the ancestors of HEAD; a parent the repository does not hold (a shallow
	// clone) ends its line of history
	graph := map[plumbing.Hash]*node{}
	stack := []plumbing.Hash{head}
	for len(stack) > 0 {
		h := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if _, seen := graph[h]; seen {
			continue
		}
		if len(graph) >= MaxCommits {
			return "", errf("git.limit", "git describe: more than %d commits to walk", MaxCommits)
		}
		if len(graph)%checkEvery == 0 {
			if err := limitErr(ctx); err != nil {
				return "", err
			}
		}
		c, err := g.commit(h)
		if err != nil {
			if errors.Is(err, plumbing.ErrObjectNotFound) && h != head {
				graph[h] = &node{}
				continue
			}
			return "", readErr("a commit", err)
		}
		graph[h] = &node{parents: c.ParentHashes, when: c.Committer.When}
		stack = append(stack, c.ParentHashes...)
	}
	var cands []plumbing.Hash
	for h := range graph {
		if _, ok := tags[h]; ok {
			cands = append(cands, h)
		}
	}
	if len(cands) == 0 {
		return "", errf("git.notag", "git describe: no tag is reachable from HEAD (%s)", short(head))
	}
	sort.Slice(cands, func(i, j int) bool {
		a, b := graph[cands[i]], graph[cands[j]]
		if !a.when.Equal(b.when) {
			return a.when.After(b.when)
		}
		return cands[i].String() < cands[j].String()
	})
	if len(cands) > MaxCandidates {
		cands = cands[:MaxCandidates]
	}
	best, bestDist := cands[0], -1
	for _, c := range cands {
		if err := limitErr(ctx); err != nil {
			return "", err
		}
		seen := map[plumbing.Hash]bool{}
		st := []plumbing.Hash{c}
		for len(st) > 0 {
			h := st[len(st)-1]
			st = st[:len(st)-1]
			if seen[h] {
				continue
			}
			seen[h] = true
			st = append(st, graph[h].parents...)
		}
		// graph holds only what HEAD reaches, and every ancestor of c is one
		if d := len(graph) - len(seen); bestDist < 0 || d < bestDist {
			best, bestDist = c, d
		}
	}
	return fmt.Sprintf("%s-%d-g%s", bestTag(tags[best]).name, bestDist, short(head)), nil
}

// dirty is whether the index differs from the HEAD tree, or the worktree from
// the index, as `git diff-index HEAD` and `git diff-files` say (untracked files
// are not counted, as in `git describe --dirty`).
func (g *repo) dirty(ctx context.Context) (bool, error) {
	if g.root == "" || g.dot == nil {
		return false, errf("git.norepo", "git: the repository has no worktree")
	}
	idx, idxTime, err := g.readIndex()
	if err != nil {
		return false, err
	}
	// 1. the index against the HEAD tree
	flat := map[string]object.TreeEntry{}
	if ref, err := g.r.Head(); err == nil {
		c, err := g.commit(ref.Hash())
		if err != nil {
			return false, readErr("HEAD", err)
		}
		if err := g.flatten(ctx, c.TreeHash, "", flat); err != nil {
			return false, err
		}
	} else if !errors.Is(err, plumbing.ErrReferenceNotFound) {
		return false, readErr("HEAD", err)
	}
	staged := 0
	for _, e := range idx.Entries {
		// stage 0 is a merged path; go-git's index.Merged constant is 1 (the
		// ancestor stage), so the number is written out
		if e.Stage != 0 || e.IntentToAdd {
			return true, nil
		}
		if !safePath(e.Name) {
			return false, errf("git.unreadable", "git: the index lists the unsafe path %q", e.Name)
		}
		te, ok := flat[e.Name]
		if !ok || te.Hash != e.Hash || te.Mode != e.Mode {
			return true, nil
		}
		staged++
	}
	if staged != len(flat) {
		return true, nil
	}
	// 2. the worktree against the index; os.Root refuses a path that leaves the
	// worktree through a symlink
	root, err := os.OpenRoot(g.root)
	if err != nil {
		return false, errf("git.unreadable", "git: opening the worktree: %v", err)
	}
	defer root.Close()
	var hashed int64
	for i, e := range idx.Entries {
		if i%checkEvery == 0 {
			if err := limitErr(ctx); err != nil {
				return false, err
			}
		}
		if e.SkipWorktree || e.Mode == filemode.Submodule {
			continue
		}
		d, err := changed(root, e, idxTime, &hashed)
		if err != nil {
			return false, err
		}
		if d {
			return true, nil
		}
	}
	return false, nil
}

// changed is whether the worktree path of e differs from its index entry. The
// stat data settles it when it matches and the entry is not racily clean (its
// mtime is not within two seconds of the index file's, whatever the file
// system's timestamp resolution); otherwise the content is hashed, with no filter
// applied, so a repository that converts line endings reads as dirty, never as
// clean when it is not.
func changed(root *os.Root, e *index.Entry, idxTime time.Time, hashed *int64) (bool, error) {
	name := filepath.FromSlash(e.Name)
	fi, err := root.Lstat(name)
	if err != nil {
		// deleted, a directory in its place, out of the worktree through a
		// symlink, unreadable: not what the index holds
		return true, nil
	}
	var kind filemode.FileMode
	switch m := fi.Mode(); {
	case m&fs.ModeSymlink != 0:
		kind = filemode.Symlink
	case m.IsRegular():
		kind = filemode.Regular
		if m&0o111 != 0 && runtime.GOOS != "windows" {
			kind = filemode.Executable
		}
	default:
		return true, nil
	}
	if kind != e.Mode && (runtime.GOOS != "windows" || kind == filemode.Symlink || e.Mode == filemode.Symlink) {
		return true, nil
	}
	if kind != filemode.Symlink && fi.Size() == int64(e.Size) && fi.ModTime().Equal(e.ModifiedAt) && e.ModifiedAt.Unix() < idxTime.Unix()-1 {
		return false, nil
	}
	if kind == filemode.Symlink {
		t, err := root.Readlink(name)
		// a link that cannot be read is not what the index holds
		return err != nil || plumbing.ComputeHash(plumbing.BlobObject, []byte(t)) != e.Hash, nil
	}
	size := fi.Size()
	if size > MaxHashBytes || *hashed+size > MaxHashBytes {
		return false, errf("git.limit", "git: more than %d bytes of the worktree to hash (%s)", MaxHashBytes, e.Name)
	}
	*hashed += size
	// a file that cannot be opened leaves f nil, which Close and Read answer with
	// os.ErrInvalid; the failed open is judged below with the read
	f, oerr := root.Open(name)
	defer f.Close()
	h := plumbing.NewHasher(plumbing.BlobObject, size)
	n, err := io.Copy(h, io.LimitReader(f, size))
	// a file that changed while it was read, or could not be, is not what the
	// index holds
	return oerr != nil || err != nil || n != size || h.Sum() != e.Hash, nil
}

// readIndex reads and decodes .git/index (an absent file is an empty index).
func (g *repo) readIndex() (*index.Index, time.Time, error) {
	f, err := g.dot.Filesystem().Open("index")
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return &index.Index{Version: 2}, time.Time{}, nil
		}
		return nil, time.Time{}, errf("git.unreadable", "git: opening the index: %v", err)
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, int64(MaxIndexBytes)+1))
	if err != nil {
		return nil, time.Time{}, errf("git.unreadable", "git: reading the index: %v", err)
	}
	if err := checkIndexHeader(b); err != nil {
		return nil, time.Time{}, err
	}
	// the index file's time decides which entries are racily clean; when it cannot
	// be read, now makes every entry racy, so each is hashed
	mt := time.Now()
	if st, err := g.dot.Filesystem().Stat("index"); err == nil {
		mt = st.ModTime()
	}
	idx := &index.Index{}
	if err := index.NewDecoder(bytes.NewReader(b)).Decode(idx); err != nil {
		return nil, time.Time{}, errf("git.unreadable", "git: decoding the index: %v", err)
	}
	// the header check has bounded the entry count
	return idx, mt, nil
}

// flatten lists the files of a tree (not its directories) by path.
func (g *repo) flatten(ctx context.Context, h plumbing.Hash, prefix string, out map[string]object.TreeEntry) error {
	if strings.Count(prefix, "/") > MaxTreeDepth {
		return errf("git.limit", "git: the HEAD tree is nested more than %d deep", MaxTreeDepth)
	}
	t, err := g.tree(h)
	if err != nil {
		return readErr("the HEAD tree", err)
	}
	for _, e := range t.Entries {
		if len(out) >= MaxEntries {
			return errf("git.limit", "git: the HEAD tree lists more than %d paths", MaxEntries)
		}
		if len(out)%checkEvery == 0 {
			if err := limitErr(ctx); err != nil {
				return err
			}
		}
		if e.Mode == filemode.Dir {
			if err := g.flatten(ctx, e.Hash, prefix+e.Name+"/", out); err != nil {
				return err
			}
			continue
		}
		out[prefix+e.Name] = e
	}
	return nil
}
