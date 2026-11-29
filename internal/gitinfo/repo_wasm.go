//go:build js || wasip1

package gitinfo

import "context"

// query: a browser or WASI build has no repository to read (and carries no
// git implementation, which keeps the WebAssembly build small).
func query(_ context.Context, _, verb string) (any, error) {
	return nil, errf("git.unavailable", "git %q: not available in a WebAssembly build", verb)
}
