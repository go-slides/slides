package deck

import (
	"strconv"

	"github.com/go-slides/slides/vfs"
	"github.com/yuin/goldmark/v2/ast"
)

// Image is one inline image of an unlocked element, with where its alternative
// text (the Marpit options live there) is in the deck file.
type Image struct {
	// ID is "<element id>.i<k>", k counting the images of the element in
	// document order.
	ID      string `json:"id"`
	Element string `json:"element"`
	// Alt is the half-open byte range of the alternative text as written,
	// between the brackets, in the file given to Parse.
	Alt [2]int `json:"alt"`
	// AltUTF16 is Alt in UTF-16 code units, for JavaScript hosts.
	AltUTF16 [2]int `json:"altUtf16"`
	// Width and Height are what the renderer reads from the alternative text:
	// "400px", "50%", "auto"..., "" when no w:/h: keyword is there.
	Width  string `json:"width,omitempty"`
	Height string `json:"height,omitempty"`
	// Background is set for a background image (the bg keyword). Its sizes
	// may be percentages of the slide; an inline image's may not (the
	// renderer leaves a percentage on an inline image alone, as Marpit does).
	Background bool `json:"background,omitempty"`
}

// VerifyOptions are the options to parse one element's own text again, to
// check how an edit reads back: the deck's, with templates off (the text is
// literal, and a template must never run for a check), no file reads (an empty
// file system, not the disk), and no theme lookup.
func (d *Deck) VerifyOptions() Options {
	o := d.opts
	o.NoTemplate = true
	o.SpanMap = true
	o.FS = vfs.NewMap(nil)
	o.BaseDir = ""
	o.Data = nil
	o.ThemeKinds = nil
	o.LineMap = false
	return o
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
		k, depth := 0, 0
		_ = ast.Walk(m.node, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
			img, ok := n.(*ast.Image)
			if !ok {
				return ast.WalkContinue, nil
			}
			if !entering {
				depth--
				return ast.WalkContinue, nil
			}
			id := el.ID + ".i" + strconv.Itoa(k)
			k++
			// An image inside an image's label (or holding one) has no label
			// range of its own: the parser's text offsets are shared.
			nested := depth > 0 || holdsImage(img)
			depth++
			if nested {
				return ast.WalkContinue, nil
			}
			a0, a1, ok := d.altSpan(img, m)
			if !ok {
				return ast.WalkContinue, nil
			}
			im := Image{ID: id, Element: el.ID, Alt: [2]int{a0, a1}, AltUTF16: [2]int{d.UTF16(a0), d.UTF16(a1)}}
			if meta := d.info[n]; meta != nil && meta.image != nil {
				im.Width, im.Height = meta.image.width, meta.image.height
				im.Background = meta.image.background
			}
			d.sm.imgs = append(d.sm.imgs, im)
			return ast.WalkContinue, nil
		})
	}
	return d.sm.imgs
}

// altSpan maps an image's label to file offsets, false when it cannot be
// placed inside its element.
func (d *Deck) altSpan(img *ast.Image, m elemMeta) (int, int, bool) {
	b0, b1 := rawLabelRange(img, d.source)
	if b0 < 0 {
		return 0, 0, false // a label with no text of its own, such as an autolink
	}
	// The label is inside the block, so its offsets are inside the element
	// (FuzzImageAltSpans holds that).
	n0, n1 := m.normStart+(b0-m.bodyStart), m.normStart+(b1-m.bodyStart)
	if d.sm.origOff != nil {
		n0, n1 = d.sm.origOff[n0], d.sm.origOff[n1]
	}
	return n0, n1, true
}

func holdsImage(img *ast.Image) bool {
	found := false
	_ = ast.Walk(img, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if _, ok := n.(*ast.Image); ok && entering && n != ast.Node(img) {
			found = true
			return ast.WalkStop, nil
		}
		return ast.WalkContinue, nil
	})
	return found
}
