package deck

import (
	"strconv"

	"github.com/yuin/goldmark/v2/ast"
)

// Image is one inline image of an unlocked element, with where its alternative
// text (the Marpit options live there) is in the deck file.
type Image struct {
	// ID is "<element id>.i<k>", k counting the images of the element in
	// document order.
	ID      string
	Element string
	// Alt is the half-open byte range of the alternative text as written,
	// between the brackets, in the file given to Parse.
	Alt [2]int
	// Width and Height are what the renderer reads from the alternative text:
	// "400px", "50%", "auto"..., "" when no w:/h: keyword is there.
	Width, Height string
}

// SizeWord reads one word of an image's alternative text as a w:/h: keyword.
// axis is 'w' or 'h'; raw is the value as written ("400", "400px", "50%",
// "auto"); size is what the renderer reads ("400px", "50%", "auto"). ok is
// false for any other word. It is the same test the renderer applies.
func SizeWord(word string) (axis byte, raw, size string, ok bool) {
	for i, ax := range []byte{'w', 'h'} {
		if m := imageMatchers[1+i].re.FindStringSubmatch(word); m != nil {
			return ax, m[1], normalizeLength(m[1]), true
		}
	}
	return 0, "", "", false
}

// Images returns the inline images of the unlocked elements, in file order,
// when Options.SpanMap was set (nil otherwise). The result is computed once;
// do not modify it.
func (d *Deck) Images() []Image {
	if d.sm == nil {
		return nil
	}
	els := d.Elements()
	if d.sm.imgDone {
		return d.sm.imgs
	}
	d.sm.imgDone = true
	for _, m := range d.sm.meta {
		el := els[m.elem]
		k := 0
		_ = ast.Walk(m.node, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
			img, ok := n.(*ast.Image)
			if !entering || !ok {
				return ast.WalkContinue, nil
			}
			id := el.ID + ".i" + strconv.Itoa(k)
			k++
			a0, a1, ok := d.altSpan(img, m, el)
			if !ok {
				return ast.WalkContinue, nil
			}
			im := Image{ID: id, Element: el.ID, Alt: [2]int{a0, a1}}
			if meta := d.info[n]; meta != nil && meta.image != nil {
				im.Width, im.Height = meta.image.width, meta.image.height
			}
			d.sm.imgs = append(d.sm.imgs, im)
			return ast.WalkContinue, nil
		})
	}
	return d.sm.imgs
}

// altSpan maps an image's label to file offsets, false when it cannot be
// placed inside its element.
func (d *Deck) altSpan(img *ast.Image, m elemMeta, el Element) (int, int, bool) {
	src := d.source
	b0, b1 := rawLabelRange(img, src)
	if b0 < 0 {
		// An empty label: find it from the destination, "](" before it.
		if img.Destination.IsOwned() || img.Destination.IsEmpty() {
			return 0, 0, false
		}
		p := img.Destination.Index().Start
		for p > 0 && (src[p-1] == '<' || src[p-1] == ' ' || src[p-1] == '\t' || src[p-1] == '\n') {
			p--
		}
		if p < 2 || src[p-1] != '(' || src[p-2] != ']' || p < 3 || src[p-3] != '[' {
			return 0, 0, false
		}
		b0, b1 = p-2, p-2
	}
	if b0 < m.bodyStart || b1 < b0 || m.normStart+(b1-m.bodyStart) > m.normEnd {
		return 0, 0, false
	}
	n0, n1 := m.normStart+(b0-m.bodyStart), m.normStart+(b1-m.bodyStart)
	if d.sm.origOff != nil {
		n0, n1 = d.sm.origOff[n0], d.sm.origOff[n1]
	}
	if n0 < el.Span[0] || n1 > el.Span[1] {
		return 0, 0, false
	}
	return n0, n1, true
}
