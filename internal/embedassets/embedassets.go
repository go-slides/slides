// Package embedassets turns the local files a built HTML page names, the
// images of its slides and the url() of its CSS, into data: URLs, so that the
// page is one file that can be mailed or moved.
//
// What a relative reference is resolved against: the page's own directory, the
// deck's. The theme CSS is inlined in the page's <style>, and CSS Values and
// Units Level 4 (4.5.1) gives a style sheet embedded in a document the base
// URL of its container: url(theme/images/a.png) in theme/custom.css is the
// file theme/images/a.png of the deck, not theme/theme/images/a.png. That is
// what Embed does, and what the browser does with the page.
//
// A data: URL is RFC 2397's "data:" [ mediatype ] [ ";base64" ] "," data.
// The RFC notes the scheme "is only useful for short values", which is why a
// total byte limit bounds the page.
package embedassets

import (
	"encoding/base64"
	"fmt"
	"html"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/go-slides/slides/diag"
)

// DefaultLimit is the most the embedded files may weigh, in total.
const DefaultLimit = 64 << 20

// Options say what Embed may read.
type Options struct {
	// Root is the deck's directory: relative references are resolved against
	// it, and no file outside it is read.
	Root string
	// Limit is the total bytes of the files embedded; 0 means DefaultLimit.
	Limit int64
}

var (
	// src="…" and poster="…" attributes; the value is HTML-escaped
	attrRE = regexp.MustCompile(`(?i)(\s(?:src|poster)\s*=\s*)("([^"]*)"|'([^']*)')`)
	// url(…) in CSS, in a <style> or a style attribute (where the quotes may be
	// &quot; or &#34;)
	urlRE = regexp.MustCompile(`(?i)url\(\s*(&quot;|&#34;|&#x22;|"|'|)([^"'()]*?)(&quot;|&#34;|&#x22;|"|'|)\s*\)`)
)

// Embed returns page with every local file it references replaced by a data:
// URL, and warnings for the references it could not read (a file that does not
// exist is left as it was). A reference that resolves outside Root, or a
// total that exceeds the limit, is an error: nothing is returned.
func Embed(page string, o Options) (string, []string, error) {
	if o.Root == "" {
		return "", nil, diag.Errorf("embed.root", "--embed-assets: no directory to read the files from")
	}
	root, err := filepath.EvalSymlinks(o.Root)
	if err == nil {
		root, err = filepath.Abs(root)
	}
	if err != nil {
		return "", nil, diag.Errorf("embed.root", "--embed-assets: %v", err)
	}
	limit := o.Limit
	if limit <= 0 {
		limit = DefaultLimit
	}
	e := &embedder{root: root, limit: limit}
	page = attrRE.ReplaceAllStringFunc(page, func(m string) string {
		sm := attrRE.FindStringSubmatch(m)
		val, quote := sm[3], `"`
		if strings.HasPrefix(sm[2], "'") {
			val, quote = sm[4], "'"
		}
		return sm[1] + quote + e.rewrite(val) + quote
	})
	page = urlRE.ReplaceAllStringFunc(page, func(m string) string {
		sm := urlRE.FindStringSubmatch(m)
		return "url(" + sm[1] + e.rewrite(sm[2]) + sm[3] + ")"
	})
	if e.err != nil {
		return "", nil, e.err
	}
	var warns []string
	if len(e.missing) > 0 {
		shown := e.missing
		more := ""
		if len(shown) > 5 {
			shown, more = shown[:5], fmt.Sprintf(" and %d more", len(e.missing)-5)
		}
		warns = append(warns, fmt.Sprintf("--embed-assets: %d referenced file(s) not found, left as written: %s%s", len(e.missing), strings.Join(shown, ", "), more))
	}
	return page, warns, nil
}

type embedder struct {
	root    string
	limit   int64
	total   int64
	missing []string
	err     error
}

// rewrite returns the reference ref, as written in the page (HTML-escaped), as
// a data: URL, or ref itself when it is not a local file. After the first
// error it reads nothing more: the first is the one reported.
func (e *embedder) rewrite(ref string) string {
	raw := strings.TrimSpace(html.UnescapeString(ref))
	if e.err != nil || raw == "" || strings.HasPrefix(raw, "#") || strings.HasPrefix(raw, "//") {
		return ref
	}
	u, err := url.Parse(raw)
	if err != nil {
		return ref
	}
	switch u.Scheme {
	case "":
	case "file":
	default: // http, https, data, blob, javascript, ...: not a local file
		return ref
	}
	path := u.Path
	if !filepath.IsAbs(path) {
		path = filepath.Join(e.root, filepath.FromSlash(path))
	}
	data, err := e.read(path)
	if err != nil {
		if os.IsNotExist(err) {
			e.missing = append(e.missing, raw)
			return ref
		}
		e.err = err
		return ref
	}
	out := "data:" + mediaType(path, data) + ";base64," + base64.StdEncoding.EncodeToString(data)
	if u.Fragment != "" {
		out += "#" + u.EscapedFragment()
	}
	return out
}

// read returns the file at path if it is a regular file under the root, and
// counts it against the limit.
func (e *embedder) read(path string) ([]byte, error) {
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, err
		}
		return nil, diag.Errorf("embed.blocked", "--embed-assets: %s: %v", path, err)
	}
	rel, err := filepath.Rel(e.root, real)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return nil, diag.Errorf("embed.blocked", "--embed-assets: %s is outside the deck's directory", path)
	}
	// before the open, which a FIFO in the deck's directory would block
	if st, err := os.Stat(real); err != nil || !st.Mode().IsRegular() {
		return nil, diag.Errorf("embed.blocked", "--embed-assets: %s is not a regular file", path)
	}
	var data []byte
	f, err := os.Open(real)
	if err == nil {
		defer f.Close()
		// one byte more than the room left says the file is over it, however
		// big it is or grows to be
		data, err = io.ReadAll(io.LimitReader(f, e.limit-e.total+1))
	}
	if err == nil && int64(len(data)) > e.limit-e.total {
		err = diag.Errorf("embed.limit", "--embed-assets: %s would bring the embedded files over the %d-byte limit (--embed-limit)", path, e.limit)
	}
	if err != nil {
		return nil, err
	}
	e.total += int64(len(data))
	return data, nil
}

// mediaType names the file by its extension, then by its content.
func mediaType(path string, data []byte) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".svg":
		return "image/svg+xml"
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	case ".avif":
		return "image/avif"
	case ".woff2":
		return "font/woff2"
	case ".woff":
		return "font/woff"
	case ".ttf":
		return "font/ttf"
	case ".otf":
		return "font/otf"
	}
	if t := mime.TypeByExtension(filepath.Ext(path)); t != "" {
		return t
	}
	return http.DetectContentType(data)
}
