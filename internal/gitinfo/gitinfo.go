// Package gitinfo answers the git template function: which tag, which commit,
// whether the worktree is dirty, for the repository that holds a deck file.
//
// A deck is untrusted input and so is the repository it sits in: a .git/config
// can make `git status` run any program (core.fsmonitor), so the git binary is
// never executed. The repository is read in Go, from the object database, the
// references and the index, and the worktree is compared with the index by stat
// data, hashing a file only when the stat data does not settle it. No hook, no
// filter, no configuration is run.
//
// Every read is bounded (see the Max constants) and runs under a deadline; a
// bound that is passed is a coded error (git.limit), never a partial answer.
// Where nothing can be answered (no repository, no tag) the error says so and
// names a code, and the caller may give an explicit fallback; there is no
// silent empty string.
package gitinfo

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/go-slides/slides/diag"
)

// The bounds of one query. They are variables so that a test can lower them
// and assert both sides of each guard; nothing else assigns them.
var (
	// MaxEntries is the number of paths read from the index and from the HEAD
	// tree.
	MaxEntries = 200_000
	// MaxIndexBytes is the size of the index file read.
	MaxIndexBytes = 64 << 20
	// MaxObjectBytes is the size of a commit, tag or tree object decoded.
	MaxObjectBytes int64 = 16 << 20
	// MaxCommits is how many commits a describe walks.
	MaxCommits = 200_000
	// MaxTags is how many tag references are read.
	MaxTags = 100_000
	// MaxHashBytes is the total size of the worktree files hashed to settle a
	// path whose stat data differs from the index (also the limit of one file).
	MaxHashBytes int64 = 256 << 20
	// MaxCandidates is how many tagged commits a describe weighs (as git's own
	// --candidates).
	MaxCandidates = 10
	// MaxTreeDepth is how deep the HEAD tree may be nested.
	MaxTreeDepth = 256
)

// checkEvery is how many items a loop handles between two looks at the deadline.
var checkEvery = 64

// AbbrevLen is the length of the abbreviated commit name.
const AbbrevLen = 7

// Verbs are the arguments of the git function.
var Verbs = []string{"describe", "tag", "commit", "dirty"}

// ValidVerb reports whether v is one of Verbs.
func ValidVerb(v string) bool {
	for _, x := range Verbs {
		if x == v {
			return true
		}
	}
	return false
}

// Errors, by code: git.verb (not a verb), git.norepo (no repository holds the
// file), git.notag (no tag to name), git.unavailable (this build cannot read a
// repository), git.limit (a bound or the deadline), git.unreadable (the
// repository is damaged or unsafe).
func errf(code, format string, args ...any) error { return diag.Errorf(code, format, args...) }

// Lookup answers verb for the repository that holds dir (a directory of the
// deck file). It returns a string, or a bool for "dirty". fallback, when given,
// is the answer in place of a git.norepo, git.notag or git.unavailable error;
// any other error is never replaced.
func Lookup(ctx context.Context, dir, verb string, fallback []string) (v any, err error) {
	// the repository is untrusted: a decoder that panics on it must not take the
	// renderer down
	defer func() {
		if r := recover(); r != nil {
			v, err = nil, errf("git.unreadable", "git %q: the repository could not be read (%v)", verb, r)
		}
	}()
	if !ValidVerb(verb) {
		return nil, errf("git.verb", "git: unknown verb %q (one of %s)", verb, strings.Join(Verbs, ", "))
	}
	if len(fallback) > 1 {
		return nil, errf("git.verb", "git: at most one fallback string, got %d arguments", len(fallback)+1)
	}
	if dir == "" {
		return withFallback(nil, errf("git.norepo", "git %q: the deck has no file on disk, so there is no repository to read", verb), verb, fallback)
	}
	v, err = query(ctx, dir, verb)
	return withFallback(v, err, verb, fallback)
}

func withFallback(v any, err error, verb string, fallback []string) (any, error) {
	if err == nil {
		return v, nil
	}
	switch diag.CodeOf(err) {
	case "git.norepo", "git.notag", "git.unavailable":
		if len(fallback) == 1 && verb != "dirty" {
			return fallback[0], nil
		}
	}
	return nil, err
}

// limitErr turns a context end into git.limit.
func limitErr(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return errf("git.limit", "git: reading the repository took longer than the deadline")
		}
		return errf("git.limit", "git: cancelled: %v", err)
	}
	return nil
}

func short(h fmt.Stringer) string { return h.String()[:AbbrevLen] }
