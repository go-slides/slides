package edit

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/go-slides/slides/deck"
)

// Unit of a Dim.
type Unit string

const (
	// Px is a length in CSS pixels, the default.
	Px Unit = "px"
	// Pct is a percentage. The syntax (w:50%) is Marpit's and the deck reads
	// it; the renderer applies it to background images, and leaves an inline
	// image's width alone (inlineStyle in the deck package).
	Pct Unit = "%"
)

// Dim is one size of a resize: Value rounded to an integer, in Unit ("" = px).
type Dim struct {
	Value float64
	Unit  Unit
}

// Resize sets the width and/or the height of an image through its w: and h:
// keywords. Image is the ID from deck.Image. A nil Dim leaves that axis alone.
type Resize struct {
	Image         string
	Width, Height *Dim
}

const (
	maxPx  = 100000
	maxPct = 10000
)

// size renders d as the renderer reads it ("400px", "50%") and as a keyword
// value ("400", "50%").
func (d *Dim) size() (read, value string, err error) {
	if d == nil || math.IsNaN(d.Value) || math.IsInf(d.Value, 0) {
		return "", "", ErrBadSize
	}
	r := math.Round(d.Value)
	switch d.Unit {
	case "", Px:
		if r < 1 || r > maxPx {
			return "", "", ErrBadSize
		}
		s := strconv.Itoa(int(r))
		return s + "px", s, nil
	case Pct:
		if r < 1 || r > maxPct {
			return "", "", ErrBadSize
		}
		s := strconv.Itoa(int(r)) + "%"
		return s, s, nil
	}
	return "", "", ErrBadSize
}

// word is a whitespace-delimited word of an alternative text, as byte offsets
// in the file.
type word struct{ start, end int }

func isSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\f' || c == '\r'
}

func words(src string, a0, a1 int) []word {
	var ws []word
	for i := a0; i < a1; {
		if isSpace(src[i]) {
			i++
			continue
		}
		j := i
		for j < a1 && !isSpace(src[j]) {
			j++
		}
		ws = append(ws, word{i, j})
		i = j
	}
	return ws
}

func (r Resize) plan(src string, d *deck.Deck) ([]TextEdit, error) {
	els := d.Elements()
	if els == nil {
		return nil, ErrNoSpanMap
	}
	var img *deck.Image
	imgs := d.Images()
	for i := range imgs {
		if imgs[i].ID == r.Image {
			img = &imgs[i]
			break
		}
	}
	if img == nil {
		if i := strings.LastIndex(r.Image, ".i"); i > 0 {
			for _, e := range els {
				if e.ID == r.Image[:i] && e.Lock != deck.Unlocked {
					return nil, ErrLocked
				}
			}
		}
		return nil, ErrNoTarget
	}
	a0, a1 := img.Alt[0], img.Alt[1]
	if a0 < 1 || a0 > a1 || a1 >= len(src) || src[a0-1] != '[' || src[a1] != ']' {
		return nil, ErrNoSpanMap
	}
	var el deck.Element
	for _, e := range els {
		if e.ID == img.Element {
			el = e
		}
	}
	if el.Lock != deck.Unlocked || el.Span[1] > len(src) {
		return nil, ErrNoSpanMap
	}

	type axis struct {
		key  byte
		dim  *Dim
		have string // what the deck reads now
	}
	axes := []axis{{'w', r.Width, img.Width}, {'h', r.Height, img.Height}}
	ws := words(src, a0, a1)
	var edits []TextEdit
	var inserts []string
	want := map[byte]string{}
	for _, ax := range axes {
		if ax.dim == nil {
			continue
		}
		read, value, err := ax.dim.size()
		if err != nil {
			return nil, err
		}
		want[ax.key] = read
		if ax.have == read {
			continue // no-op for this axis: nothing is written
		}
		// The last keyword of the axis is the one that counts.
		var tok *word
		var raw string
		for i := range ws {
			if k, rw, _, ok := deck.SizeWord(src[ws[i].start:ws[i].end]); ok && k == ax.key {
				tok, raw = &ws[i], rw
			}
		}
		if tok == nil {
			inserts = append(inserts, string(ax.key)+":"+value)
			continue
		}
		text := value
		if ax.dim.Unit != Pct && strings.HasSuffix(raw, "px") {
			text += "px" // the author wrote the unit: keep the style
		}
		edits = append(edits, TextEdit{Start: tok.end - len(raw), End: tok.end, Text: text})
	}
	if len(inserts) > 0 {
		at, text := a0, strings.Join(inserts, " ")
		if len(ws) > 0 {
			at, text = ws[len(ws)-1].end, " "+text
		}
		edits = append(edits, TextEdit{Start: at, End: at, Text: text})
	}
	if len(edits) == 0 {
		return nil, nil
	}
	// Replacements first by position; an insertion at the end of the last word
	// comes after a replacement that ends there.
	for i := 1; i < len(edits); i++ {
		for j := i; j > 0 && edits[j].Start < edits[j-1].Start; j-- {
			edits[j], edits[j-1] = edits[j-1], edits[j]
		}
	}
	if err := verify(src, el, img, edits, want); err != nil {
		return nil, err
	}
	return edits, nil
}

// verify parses the element's own text before and after the edit, alone, and
// checks that the image reads as asked and nothing else about the images
// changed. It refuses (ErrUnsafe) what would not read back.
func verify(src string, el deck.Element, img *deck.Image, edits []TextEdit, want map[byte]string) error {
	base := el.Span[0]
	before := src[base:el.Span[1]]
	shifted := make([]TextEdit, len(edits))
	for i, e := range edits {
		shifted[i] = TextEdit{Start: e.Start - base, End: e.End - base, Text: e.Text}
	}
	after, err := Apply(before, shifted)
	if err != nil {
		return err
	}
	o, err := images(before)
	if err != nil {
		return fmt.Errorf("%w: the element does not parse: %v", ErrUnsafe, err)
	}
	n, err := images(after)
	if err != nil {
		return fmt.Errorf("%w: the edited element does not parse: %v", ErrUnsafe, err)
	}
	return compare(o, n, img.Alt[0]-base, img.Width, img.Height, want)
}

// compare checks the images read before (o) and after (n) an edit of the one
// whose alt starts at alt with size w x h: same images, the target reads as
// wanted (an axis not wanted is unchanged), every other image unchanged.
func compare(o, n []deck.Image, alt int, w, h string, want map[byte]string) error {
	if len(o) != len(n) {
		return ErrUnsafe
	}
	found := false
	for i := range o {
		if o[i].ID != n[i].ID {
			return ErrUnsafe
		}
		if o[i].Alt[0] == alt && o[i].Width == w && o[i].Height == h {
			found = true
			if v, ok := want['w']; ok && n[i].Width != v {
				return ErrUnsafe
			}
			if v, ok := want['h']; ok && n[i].Height != v {
				return ErrUnsafe
			}
			if _, ok := want['w']; !ok && n[i].Width != o[i].Width {
				return ErrUnsafe
			}
			if _, ok := want['h']; !ok && n[i].Height != o[i].Height {
				return ErrUnsafe
			}
			continue
		}
		if o[i].Width != n[i].Width || o[i].Height != n[i].Height {
			return ErrUnsafe
		}
	}
	if !found {
		return ErrUnsafe
	}
	return nil
}

func images(text string) ([]deck.Image, error) {
	d, err := deck.Parse([]byte(text), deck.Options{SpanMap: true})
	if err != nil {
		return nil, err
	}
	return d.Images(), nil
}
