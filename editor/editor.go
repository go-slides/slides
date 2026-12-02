// Package editor is what an editor extension needs from go-slides, as plain
// data: a preview of the deck, its problems positioned on lines, and the
// completions and hovers for directives, kinds and template functions.
//
// It is the logic of the VS Code extension (go-slides/vscode), which runs it
// compiled to WebAssembly and only translates its results into the editor's
// types. Every entry point takes a Request: the deck and the workspace files
// the editor has read. A build reads nothing else (see vfs.Map); the files it
// wanted and did not get come back in Missing, for the editor to read and ask
// again.
package editor

import (
	"html"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/go-slides/slides"
	"github.com/go-slides/slides/deck"
	"github.com/go-slides/slides/project"
	"github.com/go-slides/slides/vfs"
)

// Request is a deck and what the editor knows around it.
type Request struct {
	// Lang is the language the help is wanted in ("fr", "pt-BR"…): the help
	// of a directive or a template function comes from the catalogue
	// RegisterHelp gave for it, English when it has none. Diagnostics stay
	// in English; their Code is what a UI explains in its own language.
	Lang string `json:"lang,omitempty"`
	// Path is the deck's path; relative paths in the deck resolve from its
	// directory.
	Path string `json:"path"`
	// Source is the deck's text, as the editor holds it (unsaved edits
	// included).
	Source string `json:"source"`
	// Files are the workspace files the editor has read, by path.
	Files map[string]string `json:"files,omitempty"`
	// Dirs are directories the editor has listed, with the names in them;
	// a subdirectory's name ends with "/". A listed file the editor has not
	// read comes back in Missing if the build reads it.
	Dirs map[string][]string `json:"dirs,omitempty"`
	// HTML allows all raw HTML. The editor sets it only when the user asked
	// for it and trusts the workspace; a configuration file's html: true is
	// not enough, since the workspace wrote it.
	HTML bool `json:"html,omitempty"`
	// NoConfig ignores slides.yaml and slides.hcl.
	NoConfig bool `json:"noConfig,omitempty"`
}

// fs is the request's file system: its files, the deck itself included.
func (r Request) fs() *vfs.Map {
	files := make(map[string][]byte, len(r.Files)+1)
	for k, v := range r.Files {
		files[k] = []byte(v)
	}
	files[r.Path] = []byte(r.Source)
	m := vfs.NewMap(files)
	for d, names := range r.Dirs {
		m.Dir(d)
		for _, n := range names {
			if sub, ok := strings.CutSuffix(n, "/"); ok {
				m.Dir(filepath.Join(d, sub))
			} else if _, held := files[filepath.Join(d, n)]; !held {
				m.Listed(filepath.Join(d, n))
			}
		}
	}
	return m
}

// config assembles the build configuration over the request's files.
func (r Request) config(m *vfs.Map) (slides.Config, error) {
	cfg, err := project.Load(r.Path, project.Options{FS: m, NoConfig: r.NoConfig})
	// An editor renders the same document on every keystroke: keep its
	// slides and re-render only those that changed.
	cfg.RenderCache = renderCacheFor(r.Path)
	// The preview syncs its scrolling with the editor by source line.
	cfg.Parse.LineMap = true
	cfg.Parse.SpanMap = true // Result.Elements, and what Plan edits
	cfg.SourceLines = true
	if r.HTML {
		cfg.HTML = deck.HTMLAll
	} else {
		cfg.HTML = deck.HTMLAllowlist
	}
	return cfg, err
}

// Result is a preview.
type Result struct {
	// HTML is the preview's markup: the theme's style element and the
	// slides, each an inline SVG that scales to the preview's width.
	HTML string `json:"html"`
	// Head and SlideHTML are HTML in parts, for a preview that patches
	// itself slide by slide instead of replacing its document: HTML is
	// Head, then each of SlideHTML (one inline SVG a slide), then "</div>".
	// Neither is a copy (Head is a slice of HTML, SlideHTML the rendered
	// slides' own strings), and neither is serialised.
	Head      string   `json:"-"`
	SlideHTML []string `json:"-"`
	// Slides counts the slides.
	Slides int `json:"slides"`
	// Diagnostics are the deck's problems; an error leaves HTML empty.
	Diagnostics []Diagnostic `json:"diagnostics"`
	// Missing are the files the build wanted and the request did not hold.
	Missing []string `json:"missing"`
	// Elements are the deck's top-level blocks with where each is written in
	// Source (byte offsets of the request's text), and Images its inline
	// images with where their alternative text is. Their ids ("s<slide>.b<n>",
	// "s<slide>.b<n>.i<k>") are what Plan takes. They are those of this
	// Source only: a gesture is planned against the text it was read from.
	// An element a template produced is listed with Lock set and no span.
	Elements []deck.Element `json:"elements"`
	Images   []deck.Image   `json:"images"`
	// Digest identifies the Source the ids above were read from (see Digest).
	// A Gesture carries it back, and Plan refuses one whose digest is not the
	// digest of the Source it is given.
	Digest string `json:"digest"`
}

// Digest is the length of the request's Source and the FNV-1a 64-bit hash of
// what the ids are, and of what they are made from. What they are: the layout
// the deck parses to, each element's id, kind, lock and span, and each image's
// id, alternative-text span and sizes. What they are made from, as text: the
// Source, its Path, NoConfig, and every file and directory listing of the
// request. The layout is the part that cannot be enumerated: a template can
// add or remove a block according to what it reads outside the request (the
// environment, the clock), and every id after it moves. Whatever the cause, a
// different layout is a different digest, so a gesture planned against another
// version is refused as stale. It binds a Gesture to what its ids were read
// from: not a defence against a forger, a check that the host did not mix two
// versions. Lang and HTML do not shift ids and are not part of it.
//
// Digest parses the deck as Plan does; Result.Digest is the same value, read
// from the deck Render already holds.
func Digest(r Request) string {
	d, _ := parseDeck(r)
	return digestOf(r, d)
}

// digestOf is Digest for a deck already parsed (nil when the parse failed:
// the layout is then empty, as it is in a Render that failed).
func digestOf(r Request, d *deck.Deck) string {
	return digestWith(r, inputsHash(r), d)
}

// inputsHash is the part of the digest that is read from the request alone:
// its Source, Path, NoConfig, files and directories. Render computes it once
// and finishes it twice (for a failure, for a success), so that a request with
// large files is not hashed twice.
func inputsHash(r Request) hasher {
	h := newHasher()
	h.field(r.Source)
	h.field(r.Path)
	h.num(btoi(r.NoConfig))
	for _, k := range slices.Sorted(maps.Keys(r.Files)) {
		h.field("f")
		h.field(k)
		h.field(r.Files[k])
	}
	for _, k := range slices.Sorted(maps.Keys(r.Dirs)) {
		h.field("d")
		h.field(k)
		names := slices.Sorted(slices.Values(r.Dirs[k]))
		h.num(len(names))
		for _, n := range names {
			h.field(n)
		}
	}
	return *h
}

// digestWith finishes an inputsHash with the layout of the parsed deck d (nil
// when the parse failed).
func digestWith(r Request, in hasher, d *deck.Deck) string {
	h := &in
	if d != nil {
		h.field("e")
		for _, e := range d.Elements() {
			h.field(e.ID)
			h.field(string(e.Kind))
			h.field(string(e.Lock))
			h.num(e.Slide)
			h.num(e.Block)
			h.num(e.Span[0])
			h.num(e.Span[1])
		}
		h.field("i")
		for _, im := range d.Images() {
			h.field(im.ID)
			h.field(im.Element)
			h.num(im.Alt[0])
			h.num(im.Alt[1])
			h.field(im.Width)
			h.field(im.Height)
		}
	}
	return strconv.Itoa(len(r.Source)) + "-" + strconv.FormatUint(uint64(*h), 16)
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

// hasher is FNV-1a 64 over strings, without copying them: hash/fnv takes
// bytes, and a 64 MiB file would be copied once to be hashed.
type hasher uint64

func newHasher() *hasher { h := hasher(14695981039346656037); return &h }

func (h *hasher) str(s string) {
	v := uint64(*h)
	for i := 0; i < len(s); i++ {
		v ^= uint64(s[i])
		v *= 1099511628211
	}
	*h = hasher(v)
}

// num hashes n as eight bytes.
func (h *hasher) num(n int) {
	v := uint64(*h)
	for i := 0; i < 8; i++ {
		v ^= uint64(byte(uint64(n) >> (8 * i)))
		v *= 1099511628211
	}
	*h = hasher(v)
}

// field hashes s with its length in front, so that two fields cannot run
// together into another pair.
func (h *hasher) field(s string) {
	h.num(len(s))
	h.str(s)
}

// PreviewCSS lays the slides out in the editor's preview: one under the
// other, full width, with a gap and a shadow.
const PreviewCSS = `#go-slides-preview{margin:0 auto}` +
	`#go-slides-preview>svg[data-marpit-svg]{display:block;width:100%;height:auto;margin:0 0 1.5em;` +
	`box-shadow:0 1px 4px rgba(0,0,0,.25)}`

// Render builds the deck's preview.
func Render(r Request) Result {
	m := r.fs()
	res := Result{Diagnostics: []Diagnostic{}, Elements: []deck.Element{}, Images: []deck.Image{}}
	in := inputsHash(r)
	res.Digest = digestWith(r, in, nil)
	cfg, err := r.config(m)
	if err != nil {
		res.Diagnostics = Diagnose(err, r.Path, r.Source)
		res.Missing = m.Missing()
		return res
	}
	b, err := slides.Render([]byte(r.Source), cfg, deck.FrameSVG)
	res.Missing = m.Missing()
	if err != nil {
		res.Diagnostics = Diagnose(err, r.Path, r.Source)
		return res
	}
	for _, w := range b.Warnings {
		res.Diagnostics = append(res.Diagnostics, warning(w, r.Path, r.Source))
	}
	var sb strings.Builder
	size := len(b.Packed.CSS) + len(PreviewCSS) + 256
	for _, s := range b.Slides {
		size += len(s.HTML)
	}
	sb.Grow(size) // one allocation for a preview of a few hundred kilobytes
	sb.WriteString(`<style id="go-slides-style">`)
	// The theme is CSS the deck chose; a </style> inside it would end the
	// element early and let the rest be read as markup.
	sb.WriteString(strings.ReplaceAll(b.Packed.CSS, "</", `<\/`))
	sb.WriteString(PreviewCSS)
	sb.WriteString(`</style><div id="go-slides-preview" class="marpit" data-slides="`)
	sb.WriteString(strconv.Itoa(len(b.Slides)))
	sb.WriteString(`" data-theme="`)
	sb.WriteString(html.EscapeString(b.Theme.Name))
	sb.WriteString(`">`)
	head := sb.Len()
	res.SlideHTML = make([]string, len(b.Slides))
	for i, s := range b.Slides {
		sb.WriteString(s.HTML)
		res.SlideHTML[i] = s.HTML
	}
	sb.WriteString(`</div>`)
	res.HTML = sb.String()
	res.Head = res.HTML[:head]
	res.Slides = len(b.Slides)
	if els := b.Deck.Elements(); els != nil {
		res.Elements = els
		res.Images = append(res.Images, b.Deck.Images()...)
	}
	res.Digest = digestWith(r, in, b.Deck)
	return res
}

// Detect reports whether a Markdown document is a deck to preview: its
// front matter sets slides: true, or marp: true when marp is set. The
// editor leaves marp: true to Marp for VS Code when that extension is
// installed, so that the two do not both render the same document. An HCL
// front matter (---hcl) says slides = true or marp = true.
func Detect(src string, marp bool) bool {
	fm, isHCL, ok := frontMatter(src)
	if !ok {
		return false
	}
	sep := ":"
	if isHCL {
		sep = "="
	}
	for line := range strings.SplitSeq(fm, "\n") {
		if line == "" || line[0] == ' ' || line[0] == '\t' {
			continue // blank, or nested under another key
		}
		key, val, found := strings.Cut(line, sep)
		if !found {
			continue
		}
		key, val = strings.TrimSpace(key), strings.TrimSpace(val)
		if i := strings.Index(val, " #"); i >= 0 {
			val = strings.TrimSpace(val[:i]) // a trailing comment
		}
		if val != "true" {
			continue
		}
		if key == "slides" || marp && key == "marp" {
			return true
		}
	}
	return false
}

// frontMatter returns the text of a leading front matter, the way
// markdown-it-front-matter (and deck.Parse) delimit it: a first line of at
// least three dashes, closed by a line of at least as many.
func frontMatter(src string) (text string, isHCL, ok bool) {
	src = strings.ReplaceAll(src, "\r\n", "\n")
	first, rest, found := strings.Cut(src, "\n")
	n := len(first) - len(strings.TrimLeft(first, "-"))
	if n < 3 || !found {
		return "", false, false
	}
	isHCL = strings.TrimRight(first, " \t") == "---hcl"
	var b strings.Builder
	for rest != "" {
		line, after, _ := strings.Cut(rest, "\n")
		t := strings.TrimLeft(line, " ")
		d := len(t) - len(strings.TrimLeft(t, "-"))
		if len(line)-len(t) <= 3 && d >= n && strings.Trim(t[d:], " ") == "" {
			return b.String(), isHCL, true
		}
		b.WriteString(line + "\n")
		rest = after
	}
	return b.String(), isHCL, true
}
