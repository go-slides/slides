package deck

import (
	"bytes"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/yuin/goldmark/v2/ast"
)

// ElemKind names what an Element is, in a vocabulary of our own that does not
// move with the Markdown parser: ElemHeading "heading", ElemParagraph
// "paragraph", ElemList "list", ElemCode "code" (indented or fenced),
// ElemQuote "quote", ElemHTML "html", ElemTable "table", ElemMath "math", and
// ElemOther "other" for anything else.
type ElemKind string

// The kinds of an Element: part of the JSON contract.
const (
	ElemHeading   ElemKind = "heading"
	ElemParagraph ElemKind = "paragraph"
	ElemList      ElemKind = "list"
	ElemCode      ElemKind = "code"
	ElemQuote     ElemKind = "quote"
	ElemHTML      ElemKind = "html"
	ElemTable     ElemKind = "table"
	ElemMath      ElemKind = "math"
	ElemOther     ElemKind = "other"
)

// elemKind maps the parser's name of a node kind to ours.
func elemKind(parser string) ElemKind {
	switch parser {
	case "Heading":
		return ElemHeading
	case "Paragraph", "TextBlock":
		return ElemParagraph
	case "List":
		return ElemList
	case "CodeBlock", "FencedCodeBlock":
		return ElemCode
	case "Blockquote":
		return ElemQuote
	case "HTMLBlock":
		return ElemHTML
	case "Table":
		return ElemTable
	case "MathBlock":
		return ElemMath
	}
	return ElemOther
}

// UTF16 converts a byte offset of the file given to Parse (as Element.Span,
// Image.Alt and an edit's offsets are) to an offset in UTF-16 code units, which
// is how JavaScript and VS Code count. An offset inside a character gives the
// offset after it. Without Options.SpanMap it returns off unchanged.
func (d *Deck) UTF16(off int) int {
	if d.sm == nil {
		return off
	}
	if !d.sm.u16done {
		d.sm.u16done = true
		d.sm.u16 = utf16Table(d.sm.src)
	}
	if d.sm.u16 == nil {
		return off
	}
	return d.sm.u16[max(0, min(off, len(d.sm.u16)-1))]
}

// utf16Table maps each byte offset of s (and len(s)) to UTF-16 units, nil when
// s is ASCII, where they are the same.
func utf16Table(s string) []int {
	ascii := true
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			ascii = false
			break
		}
	}
	if ascii {
		return nil
	}
	t := make([]int, len(s)+1)
	u := 0
	for i := 0; i < len(s); {
		r, n := utf8.DecodeRuneInString(s[i:])
		w := 1
		if r >= 0x10000 {
			w = 2
		}
		t[i] = u
		u += w
		for k := 1; k < n; k++ {
			t[i+k] = u
		}
		i += n
	}
	t[len(s)] = u
	return t
}

// LockReason says why an Element has no editable span in the deck file.
type LockReason string

const (
	// Unlocked: the element is literal text of the file and Span is set.
	Unlocked LockReason = ""
	// Templated: a template produced (or repeated, or reshaped) the text.
	Templated LockReason = "templated"
	// Normalised: the span holds a NUL, which the parser read as U+FFFD, so
	// its bytes are not the text the block renders. (CR and CRLF are fine:
	// they are the file's own line breaks.)
	Normalised LockReason = "normalised"
	// Synthesised: the parser made the block up; no source text has it.
	Synthesised LockReason = "synthesised"
)

// Element is one rendered top-level block of a slide, with where it was
// written in the deck file.
type Element struct {
	// ID is stable within one parse: "s<slide>.b<block>".
	ID    string   `json:"id"`
	Kind  ElemKind `json:"kind"`
	Slide int      `json:"slide"`
	// Block is the index of the block in its slide.
	Block int `json:"block"`
	// Span is the half-open byte range [start,end) of the FILE (the bytes
	// given to Parse, front matter and CRLF included) holding the block: from
	// the start of its first line to the end of its last non-blank line, no
	// line break included. Link reference definitions that follow the block
	// without a block between are part of it. Span is {0,0} when Lock is set.
	// Span counts bytes; SpanUTF16 is the same range in UTF-16 code units,
	// for JavaScript hosts (see Deck.UTF16). The two are equal in ASCII.
	Span      [2]int `json:"span"`
	SpanUTF16 [2]int `json:"spanUtf16"`
	// Lock is Unlocked for an element that is literal text of the file.
	Lock LockReason `json:"lock,omitempty"`
}

// Elements returns the top-level blocks of every slide with their byte spans
// in the deck file, in file order, when Options.SpanMap was set (nil
// otherwise). Spans of unlocked elements never overlap and src[Span[0]:Span[1]]
// is exactly the block's text. The result is computed once; do not modify it.
func (d *Deck) Elements() []Element {
	if d.sm == nil {
		return nil
	}
	if !d.sm.done {
		d.sm.done = true
		d.sm.elems = d.buildElements()
	}
	return d.sm.elems
}

// spanState is what Parse keeps, under Options.SpanMap, to map offsets of the
// parsed Markdown back to the file.
type spanState struct {
	src  string // the file as given
	norm string // the file after CR/NUL normalisation
	// origOff maps an offset of norm to its offset in src; nil when the
	// normalisation changed nothing.
	origOff []int
	fmBytes int // bytes of norm the front matter took
	// identity: the templates changed nothing, so body offset + fmBytes is the
	// offset in norm. Otherwise lineOwn and lineMap (the deck's) decide.
	identity bool
	lineOwn  []bool

	done  bool
	elems []Element
	meta  []elemMeta // the unlocked elements, for Images

	imgDone bool
	imgs    []Image

	u16done bool
	u16     []int // see UTF16
}

// elemMeta ties an unlocked element to its node and to where its text sits in
// the parsed Markdown (bodyStart) and in the normalised file (normStart..normEnd).
type elemMeta struct {
	elem               int
	node               ast.Node
	bodyStart          int
	normStart, normEnd int
}

// normOffsets returns the normalised form of src and, when it differs, the
// offset in src of every byte of it (plus len(src) at the end).
func normOffsets(src string) (string, []int) {
	if !strings.ContainsAny(src, "\r\x00") {
		return src, nil
	}
	var b strings.Builder
	off := make([]int, 0, len(src)+1)
	for i := 0; i < len(src); i++ {
		switch src[i] {
		case '\r':
			b.WriteByte('\n')
			off = append(off, i)
			if i+1 < len(src) && src[i+1] == '\n' {
				i++
			}
		case 0:
			b.WriteString("�")
			off = append(off, i, i, i)
		default:
			b.WriteByte(src[i])
			off = append(off, i)
		}
	}
	off = append(off, len(src))
	return b.String(), off
}

// nodeOffset returns the byte offset in the parsed Markdown where a block
// starts, -1 when it has none.
func nodeOffset(n ast.Node) int {
	for c := n; c != nil; c = c.FirstChild() {
		// A table's own position is that of the paragraph it was cut from
		// (a line or more above it); its header row is where it starts.
		if c.Kind().String() == "Table" && c.FirstChild() != nil {
			continue
		}
		if p := c.Pos(); p >= 0 {
			return p
		}
	}
	return -1
}

func blankLine(s []byte) bool { return len(bytes.Trim(s, " \t")) == 0 }

func (d *Deck) buildElements() []Element {
	sm := d.sm
	src := d.source
	// Where each block starts and ends in the parsed Markdown.
	var kids []ast.Node
	var starts []int
	var mid []bool
	for n := d.doc.FirstChild(); n != nil; n = n.NextSibling() {
		kids = append(kids, n)
		if o := nodeOffset(n); o >= 0 {
			o = min(o, len(src))
			ls := lineStart(src, o)
			// A block that starts after other text on its line (a parser
			// quirk) shares that line: it has no span of its own.
			mid = append(mid, !blankLine(src[ls:o]))
			starts = append(starts, ls)
			continue
		}
		mid = append(mid, false)
		starts = append(starts, -1)
	}
	// the body line starts of the normalised file, for templated decks
	var normLines []int
	var useCount []int
	if !sm.identity {
		normLines = []int{0}
		for i := 0; i < len(sm.norm); i++ {
			if sm.norm[i] == '\n' {
				normLines = append(normLines, i+1)
			}
		}
		useCount = make([]int, len(normLines))
		for l, own := range sm.lineOwn {
			if own && l < len(d.lineMap) && d.lineMap[l] >= 0 && d.lineMap[l] < len(useCount) {
				useCount[d.lineMap[l]]++
			}
		}
	}

	var out []Element
	si, bi := 0, 0
	prevEnd := 0
	for i, n := range kids {
		if n.Kind() == ast.KindThematicBreak {
			continue
		}
		for si < len(d.Slides) && bi >= len(d.Slides[si].nodes) {
			si++
			bi = 0
		}
		if si >= len(d.Slides) {
			break
		}
		el := Element{Kind: elemKind(n.Kind().String()), Slide: si, Block: bi}
		el.ID = "s" + strconv.Itoa(si) + ".b" + strconv.Itoa(bi)
		bi++
		a := starts[i]
		if a < 0 || mid[i] {
			el.Lock = Synthesised
			out = append(out, el)
			continue
		}
		next := len(src)
		for j := i + 1; j < len(kids); j++ {
			if starts[j] >= 0 {
				next = starts[j]
				break
			}
		}
		if a < prevEnd {
			// The parser put this block where the last one ended (it cut
			// a table out of a paragraph): no span that would not overlap.
			el.Lock = Synthesised
			out = append(out, el)
			continue
		}
		e := next
		for e > a {
			if src[e-1] == '\n' {
				e--
				continue
			}
			ls := lineStart(src, e)
			if ls > a && blankLine(src[ls:e]) {
				e = ls
				continue
			}
			break
		}
		if e <= a {
			el.Lock = Synthesised
			out = append(out, el)
			continue
		}
		prevEnd = e
		ns, ne, ok := d.toNorm(a, e, normLines, useCount)
		if !ok {
			el.Lock = Templated
			out = append(out, el)
			continue
		}
		os, oe := ns, ne
		if sm.origOff != nil {
			os, oe = sm.origOff[ns], sm.origOff[ne]
			// CR and CRLF line breaks are the file's own bytes and stay in
			// the span; a NUL is not: the parser read U+FFFD there.
			if strings.IndexByte(sm.src[os:oe], 0) >= 0 {
				el.Lock = Normalised
				out = append(out, el)
				continue
			}
		}
		el.Span = [2]int{os, oe}
		el.SpanUTF16 = [2]int{d.UTF16(os), d.UTF16(oe)}
		sm.meta = append(sm.meta, elemMeta{elem: len(out), node: n, bodyStart: a, normStart: ns, normEnd: ne})
		out = append(out, el)
	}
	return out
}

// toNorm maps the body span [a,e) to offsets of the normalised file, false
// when some line of it is not a one-to-one copy of a line of the file.
func (d *Deck) toNorm(a, e int, normLines, useCount []int) (int, int, bool) {
	sm := d.sm
	if sm.identity {
		return sm.fmBytes + a, sm.fmBytes + e, true
	}
	la, lb := d.lineIndex(a), d.lineIndex(e-1)
	prev := -1
	for l := la; l <= lb; l++ {
		// A line without its own mark inherits its source line from the line
		// above; it cannot also equal that source line's text (the source
		// line holds the template tag that made it), so the text check below
		// refuses it and no ownership test is needed here.
		s := d.lineMap[l]
		if s < 0 || s >= len(normLines) || useCount[s] != 1 || (prev >= 0 && s != prev+1) {
			return 0, 0, false
		}
		prev = s
		if bodyLine(d.source, d.lineStarts, l) != fileLine(sm.norm, normLines, s) {
			return 0, 0, false
		}
	}
	sa, sb := d.lineMap[la], d.lineMap[lb]
	return normLines[sa] + a - d.lineStarts[la], normLines[sb] + e - d.lineStarts[lb], true
}

func bodyLine(src []byte, starts []int, l int) string {
	e := len(src)
	if l+1 < len(starts) {
		e = starts[l+1] - 1
	}
	return string(src[starts[l]:e])
}

func fileLine(s string, starts []int, l int) string {
	e := len(s)
	if l+1 < len(starts) {
		e = starts[l+1] - 1
	}
	return s[starts[l]:e]
}
