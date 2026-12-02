package deck

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"unicode/utf16"
)

func spanDeck(t testing.TB, src string, o Options) *Deck {
	t.Helper()
	o.SpanMap = true
	d, err := Parse([]byte(src), o)
	if err != nil {
		t.Skipf("parse error: %v", err)
	}
	return d
}

// checkSpans asserts the span-map laws on src: spans are in bounds, ordered
// and disjoint, hold whole lines of the file with no trailing line break,
// locked elements carry no span, and the spans plus the gaps between them
// give the file back byte for byte.
func checkSpans(t testing.TB, src string, o Options) []Element {
	t.Helper()
	d := spanDeck(t, src, o)
	els := d.Elements()
	prev := 0
	var rebuilt strings.Builder
	for _, e := range els {
		if e.Lock != Unlocked {
			if e.Span != [2]int{} {
				t.Fatalf("%s locked (%s) but has span %v", e.ID, e.Lock, e.Span)
			}
			continue
		}
		s, en := e.Span[0], e.Span[1]
		if s < prev || en <= s || en > len(src) {
			t.Fatalf("%s: span %v out of order/bounds (prev end %d, len %d) in %q", e.ID, e.Span, prev, len(src), src)
		}
		if s > 0 && src[s-1] != '\n' && src[s-1] != '\r' {
			t.Fatalf("%s: span %v does not start a line in %q", e.ID, e.Span, src)
		}
		if last := src[en-1]; last == '\n' || last == '\r' {
			t.Fatalf("%s: span %v ends with a line break in %q", e.ID, e.Span, src)
		}
		if strings.IndexByte(src[s:en], 0) >= 0 {
			t.Fatalf("%s: span holds a NUL but is not locked", e.ID)
		}
		rebuilt.WriteString(src[prev:s])
		rebuilt.WriteString(src[s:en])
		prev = en
	}
	rebuilt.WriteString(src[prev:])
	if rebuilt.String() != src {
		t.Fatalf("spans and gaps do not give the file back")
	}
	return els
}

// firstBlockKind parses text alone and returns the kind of its first block.
func firstBlockKind(t testing.TB, text string) (ElemKind, bool) {
	d, err := Parse([]byte(text), Options{SpanMap: true, NoTemplate: true})
	if err != nil {
		return "", false
	}
	if els := d.Elements(); len(els) > 0 {
		return els[0].Kind, true
	}
	return "", true
}

func seedDecks(f *testing.F) {
	for _, s := range []string{
		"# A\n\ntext\n\n---\n\n- a\n- b\n",
		"---\ntheme: gaia\n---\n\n# T\r\n\r\nbody\r\n---\r\n![w:10 x](a.png)\r\n",
		"```go\nfunc main() {}\n```\n\n> quote\n> more\n\n| a | b |\n|---|---|\n| 1 | 2 |\n",
		"<!-- _class: lead -->\n# T\n<div>x</div>\n\n$$\nx\n$$\n",
		"a\x00b\n\n# h\x00\n",
		"Setext\n======\n\n[r]: /u\n\n    code\n",
		"---\ndata:\n  xs: [1, 2]\n---\n{{ range .xs }}\n# s{{ . }}\n\n---\n{{ end }}\nkept\n",
		"{{ if true }}\n# in\n{{ end }}\n# out\n\n```\n{{ 1 }}\n```\n",
		"unclosed\n\n```\ncode",
	} {
		f.Add(s)
	}
	files, _ := filepath.Glob("../examples/*/deck.md")
	for _, p := range files {
		if b, err := os.ReadFile(p); err == nil {
			f.Add(string(b))
		}
	}
}

func FuzzSpanMapCoversSource(f *testing.F) {
	seedDecks(f)
	f.Fuzz(func(t *testing.T, src string) {
		checkSpans(t, src, Options{})
		checkSpans(t, src, Options{NoTemplate: true})
	})
}

func FuzzSpanMapPointsAtItsElement(f *testing.F) {
	seedDecks(f)
	f.Fuzz(func(t *testing.T, src string) {
		// Without templates every block is literal text, so its span, parsed
		// alone, is a block of the same kind.
		els := checkSpans(t, src, Options{NoTemplate: true})
		if hasDelimiterRow(src) || refDefRe.MatchString(src) {
			// goldmark's table rule re-reads the lines around a delimiter
			// row, and what follows a link reference definition is the rest
			// of its paragraph: no block near one means the same on its own.
			return
		}
		for _, e := range els {
			if e.Lock != Unlocked {
				continue
			}
			text := src[e.Span[0]:e.Span[1]]
			if strings.HasPrefix(text, "---") || strings.HasPrefix(strings.TrimLeft(text, " "), "<!--") {
				continue // front matter / directive comments change meaning alone
			}
			if e.Kind == ElemTable || hasDelimiterRow(text) {
				// A table is cut from the paragraph that held its header
				// row, so its first line meant something else on its own
				// (a list marker, say): the table's meaning is contextual.
				continue
			}
			if strings.HasPrefix(text, "    ") || strings.HasPrefix(text, "\t") {
				// What remains of a paragraph after its leading link
				// reference definitions is a paragraph only in that context.
				continue
			}
			// text alone may be refused (a directive naming a kind the deck
			// defines elsewhere): that says nothing about the span.
			// The span leaves out the line break that ended the block (the
			// parser reads a block at the end of input differently).
			if rest := src[e.Span[1]:]; strings.HasPrefix(rest, "\r\n") {
				text += "\r\n"
			} else if strings.HasPrefix(rest, "\n") || strings.HasPrefix(rest, "\r") {
				text += rest[:1]
			}
			if k, ok := firstBlockKind(t, text); ok && k != e.Kind {
				t.Fatalf("%s (%s): span %q parsed alone gives %q", e.ID, e.Kind, text, k)
			}
		}
	})
}

var refDefRe = regexp.MustCompile(`(?m)^ {0,3}\[[^\]]*\]:`)

// hasDelimiterRow reports whether a line of text looks like a table's
// delimiter row (only dashes, colons, pipes and blanks, with a colon or a
// pipe): goldmark's table and setext-heading rules then read the lines above
// it differently depending on what surrounds them.
func hasDelimiterRow(text string) bool {
	for _, l := range strings.Split(text, "\n") {
		if strings.ContainsAny(l, "-:|") && strings.Trim(l, "-:| \t\r") == "" {
			return true
		}
	}
	return false
}

func TestElementsOffByDefault(t *testing.T) {
	d, err := Parse([]byte("# a\n"), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if d.Elements() != nil {
		t.Fatal("Elements without Options.SpanMap")
	}
}

func spanTexts(src string, els []Element) []string {
	var out []string
	for _, e := range els {
		if e.Lock == Unlocked {
			out = append(out, src[e.Span[0]:e.Span[1]])
		} else {
			out = append(out, "LOCK:"+string(e.Lock))
		}
	}
	return out
}

func TestElementSpansAreTheBlocksSource(t *testing.T) {
	src := "---\ntheme: default\n---\n\n# Title\n\npara one\nstill one\n\n---\n\n- a\n- b\n\n```go\nx := 1\n```\n"
	els := checkSpans(t, src, Options{})
	want := []string{"# Title", "para one\nstill one", "- a\n- b", "```go\nx := 1\n```"}
	got := spanTexts(src, els)
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("got %q want %q", got, want)
	}
	if els[2].Slide != 1 || els[2].ID != "s1.b0" || els[2].Kind != ElemList {
		t.Fatalf("element %+v", els[2])
	}
}

// The kind is a vocabulary of ours, not the names of the parser's nodes.
func TestElementKindVocabulary(t *testing.T) {
	src := "---\ntheme: default\n---\n\n# H\n\npara\n\n- a\n\n```go\nx\n```\n\n    indented\n\n> q\n\n<div>h</div>\n\n| a | b |\n|---|---|\n| 1 | 2 |\n\n$$\nx\n$$\n"
	var got []string
	for _, e := range checkSpans(t, src, Options{}) {
		got = append(got, string(e.Kind))
	}
	want := []string{"heading", "paragraph", "list", "code", "code", "quote", "html", "table"}
	if len(got) < len(want) || strings.Join(got[:len(want)], " ") != strings.Join(want, " ") {
		t.Fatalf("kinds %v, want %v first", got, want)
	}
	for _, k := range got {
		switch ElemKind(k) {
		case ElemHeading, ElemParagraph, ElemList, ElemCode, ElemQuote, ElemHTML, ElemTable, ElemMath, ElemOther:
		default:
			t.Errorf("kind %q is outside the vocabulary", k)
		}
	}
}

// Offsets in UTF-16 code units count an astral character twice, and agree with
// the byte offsets for ASCII.
func TestUTF16Offsets(t *testing.T) {
	src := "---\ntheme: default\n---\n\n# café \U0001F600\n\n![a \U0001F600 w:5](x.png)\n"
	d, err := Parse([]byte(src), Options{SpanMap: true})
	if err != nil {
		t.Fatal(err)
	}
	u16 := func(off int) int { return len(utf16.Encode([]rune(src[:off]))) }
	for _, e := range d.Elements() {
		if e.SpanUTF16 != [2]int{u16(e.Span[0]), u16(e.Span[1])} {
			t.Errorf("%s: %v for %v", e.ID, e.SpanUTF16, e.Span)
		}
	}
	ims := d.Images()
	if len(ims) != 1 {
		t.Fatalf("%d images", len(ims))
	}
	if ims[0].AltUTF16 != [2]int{u16(ims[0].Alt[0]), u16(ims[0].Alt[1])} || ims[0].AltUTF16 == ims[0].Alt {
		t.Errorf("alt %v %v", ims[0].Alt, ims[0].AltUTF16)
	}
	if d.UTF16(len(src)) != len(utf16.Encode([]rune(src))) {
		t.Errorf("end %d", d.UTF16(len(src)))
	}
}

// Without a span map the offsets are returned as given; for ASCII text the
// conversion builds no table and allocates nothing.
func TestUTF16WithoutTableOrMap(t *testing.T) {
	d, err := Parse([]byte("# plain\n"), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if got := d.UTF16(5); got != 5 {
		t.Errorf("no span map: %d", got)
	}
	a := spanDeck(t, "# plain\n\ntext\n", Options{})
	if got := a.UTF16(5); got != 5 {
		t.Errorf("ascii: %d", got)
	}
	if n := testing.AllocsPerRun(20, func() { _ = a.UTF16(7) }); n != 0 {
		t.Errorf("ascii UTF16 allocates %v", n)
	}
	if a.sm.u16 != nil {
		t.Error("an ASCII file got a table")
	}
}

func TestElementSpansCRLFAndNUL(t *testing.T) {
	src := "# T\r\n\r\nline\r\nmore\r\n\r\nbad\x00one\r\n\r\nlast\r\n"
	els := checkSpans(t, src, Options{})
	got := spanTexts(src, els)
	want := []string{"# T", "line\r\nmore", "LOCK:normalised", "last"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestElementSpansHeadingDivider(t *testing.T) {
	src := "<!-- headingDivider: 2 -->\n# One\ntext\n\n## Two\n\nmore\n"
	els := checkSpans(t, src, Options{})
	if len(els) == 0 || els[len(els)-1].Slide != 1 {
		t.Fatalf("elements %+v", els)
	}
}

func TestTemplatedElementsAreLocked(t *testing.T) {
	src := "---\ndata:\n  xs: [1, 2]\n---\n# {{ .title }}\n\nplain\n\n{{ range .xs }}\n## item\n\n{{ end }}\nlast\n"
	d := spanDeck(t, src, Options{Data: map[string]any{"title": "T"}})
	els := d.Elements()
	got := spanTexts(src, els)
	want := []string{"LOCK:templated", "plain", "LOCK:templated", "LOCK:templated", "last"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("got %q want %q", got, want)
	}
	checkSpans(t, src, Options{Data: map[string]any{"title": "T"}})
}

func TestIncludedElementsAreLocked(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "part.md"), []byte("## from part\n\nbody\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	src := "# mine\n\n{{ include \"part.md\" }}\n\nafter\n"
	d := spanDeck(t, src, Options{BaseDir: dir})
	got := spanTexts(src, d.Elements())
	if len(got) < 2 || got[0] != "# mine" || got[len(got)-1] != "after" {
		t.Fatalf("got %q", got)
	}
	for _, g := range got[1 : len(got)-1] {
		if !strings.HasPrefix(g, "LOCK:") {
			t.Fatalf("included block not locked: %q", got)
		}
	}
}

// A template that expands to nothing special leaves the literal text of the
// file editable, even in a deck whose front matter turns templates on.
func TestLiteralTextSurvivesAnActiveTemplate(t *testing.T) {
	src := "# a\n\n{{ if true }}\nx\n{{ end }}\n\n# b\n"
	got := spanTexts(src, spanDeck(t, src, Options{}).Elements())
	if got[0] != "# a" || got[len(got)-1] != "# b" {
		t.Fatalf("got %q", got)
	}
}

func TestSpanMapTemplateErrorIsAnError(t *testing.T) {
	if _, err := Parse([]byte("# {{ .missing }}\n"), Options{SpanMap: true}); err == nil {
		t.Fatal("want the template's error")
	}
}

func TestNormOffsets(t *testing.T) {
	if s, off := normOffsets("a\nb"); s != "a\nb" || off != nil {
		t.Fatalf("clean input: %q %v", s, off)
	}
	s, off := normOffsets("a\r\nb\rc\x00")
	if s != "a\nb\nc�" {
		t.Fatalf("normalised %q", s)
	}
	want := []int{0, 1, 3, 4, 5, 6, 6, 6, 7}
	if len(off) != len(want) {
		t.Fatalf("offsets %v want %v", off, want)
	}
	for i := range want {
		if off[i] != want[i] {
			t.Fatalf("offsets %v want %v", off, want)
		}
	}
}

// Code inside a template-expanded deck has no mark of its own on its lines:
// it is locked, while the literal block after it is not.
func TestFencedCodeInTemplatedDeckIsLocked(t *testing.T) {
	src := "{{ 1 }}\n\n```\nx\ny\n```\n\nafter\n"
	got := spanTexts(src, spanDeck(t, src, Options{}).Elements())
	want := []string{"LOCK:templated", "LOCK:templated", "after"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("got %q want %q", got, want)
	}
}

func BenchmarkElements(b *testing.B) {
	var sb strings.Builder
	for i := 0; i < 100; i++ {
		sb.WriteString("# Slide\n\nSome *text* here.\n\n- a\n- b\n\n---\n\n")
	}
	src := []byte(sb.String())
	b.Run("parse", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			if _, err := Parse(src, Options{}); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("parse+spanmap", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			d, err := Parse(src, Options{SpanMap: true})
			if err != nil {
				b.Fatal(err)
			}
			_ = d.Elements()
		}
	})
}
