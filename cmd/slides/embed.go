package main

import (
	"path/filepath"

	"github.com/go-slides/slides/diag"
	"github.com/go-slides/slides/internal/embedassets"
)

// embed returns the page with the local files it names carried as data: URLs
// (--embed-assets). Like the PDF and the images, it reads local files only when
// --allow-local-files says so, and only under the deck's directory.
func (o *options) embed(e env, page, path string) (string, error) {
	if !o.allowLocalFiles {
		return "", diag.Errorf("embed.blocked", "--embed-assets reads local files: add --allow-local-files (only files under the deck's directory are read)")
	}
	if o.embedLimit <= 0 || o.embedLimit > 1<<20 {
		return "", diag.Errorf("embed.limit", "--embed-limit %d: want a number of MiB in 1 to %d", o.embedLimit, 1<<20)
	}
	dir, err := filepath.Abs(filepath.Dir(path))
	if err != nil {
		return "", err
	}
	out, warns, err := embedassets.Embed(page, embedassets.Options{Root: dir, Limit: int64(o.embedLimit) << 20})
	if err != nil {
		return "", err
	}
	e.warn(warns)
	return out, nil
}
