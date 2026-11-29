package interp

import (
	"context"
	"time"

	"github.com/go-slides/slides/internal/gitinfo"
)

// gitFunc is the git template function: {{ git "describe" }}, "tag", "commit"
// or "dirty", read from the repository that holds the file being expanded
// (opts.BaseDir, so an included file asks about its own repository), never the
// working directory. An optional second argument is what a tag or a repository
// that is missing gives instead of an error. The repository is read in Go and
// the git binary is never run (internal/gitinfo); the read shares the
// expansion's deadline. A deck read from a virtual file system (opts.FS) has no
// repository on disk.
func gitFunc(opts Options, lim *limits) func(verb string, fallback ...string) (any, error) {
	type key struct{ dir, verb, fb string }
	type res struct {
		v   any
		err error
	}
	memo := map[key]res{}
	return func(verb string, fallback ...string) (any, error) {
		if v, ok := gitinfo.Override(opts.Data, verb); ok {
			return v, nil // --set git.<verb>=…: the repository is not read
		}
		dir := opts.BaseDir
		if opts.FS != nil {
			dir = ""
		}
		k := key{dir, verb, ""}
		if len(fallback) == 1 {
			k.fb = "1" + fallback[0]
		}
		if r, ok := memo[k]; ok {
			return r.v, r.err
		}
		ctx, cancel := context.WithDeadline(context.Background(), lim.start.Add(maxDuration))
		defer cancel()
		if time.Until(lim.start.Add(maxDuration)) <= 0 {
			cancel()
		}
		v, err := gitinfo.Lookup(ctx, dir, verb, fallback)
		memo[k] = res{v, err}
		return v, err
	}
}
