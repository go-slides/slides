package deck

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/yuin/goldmark/v2/ast"
)

func checkImages(t testing.TB, src string) {
	t.Helper()
	d, err := Parse([]byte(src), Options{SpanMap: true})
	if err != nil {
		return
	}
	span := map[string][2]int{}
	for _, e := range d.Elements() {
		if e.Lock == Unlocked {
			span[e.ID] = e.Span
		}
	}
	seen := map[string]bool{}
	for _, im := range d.Images() {
		if seen[im.ID] {
			t.Fatalf("duplicate image id %s in %q", im.ID, src)
		}
		seen[im.ID] = true
		sp, ok := span[im.Element]
		if !ok {
			t.Fatalf("%s: image of a locked or unknown element %s in %q", im.ID, im.Element, src)
		}
		a0, a1 := im.Alt[0], im.Alt[1]
		if a0 < sp[0]+1 || a1 > sp[1] || a0 > a1 || a1 >= len(src) || src[a0-1] != '[' || src[a1] != ']' {
			t.Fatalf("%s: alt [%d,%d) is not between brackets inside the element %v in %q", im.ID, a0, a1, sp, src)
		}
		// The renderer's reading of the alt is the last w:/h: word of it.
		var w, h string
		for _, word := range strings.Fields(src[a0:a1]) {
			if ax, _, size, ok := SizeWord(word); ok {
				if ax == 'w' {
					w = size
				} else {
					h = size
				}
			}
		}
		if im.Width != w || im.Height != h {
			t.Fatalf("%s reads %q x %q, the alt %q says %q x %q in %q", im.ID, im.Width, im.Height, src[a0:a1], w, h, src)
		}
	}
}

func TestImagesOffByDefault(t *testing.T) {
	d, err := Parse([]byte("![](a.png)\n"), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if d.Images() != nil {
		t.Error("Images without SpanMap")
	}
}

func TestImageAltSpans(t *testing.T) {
	src := "# T\r\n\r\n![w:1  x](a.png) and ![](b.png) ![ ](c.png)\r\n\r\n- ![*e* h:5%](d.png)\r\n"
	checkImages(t, src)
	d, err := Parse([]byte(src), Options{SpanMap: true})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, im := range d.Images() {
		got = append(got, im.ID+"="+src[im.Alt[0]:im.Alt[1]]+"|"+im.Width+"|"+im.Height)
	}
	if len(got) != 4 || got[0] != "s0.b1.i0=w:1  x|1px|" || got[1] != "s0.b1.i1=||" || got[2] != "s0.b1.i2= ||" || got[3] != "s0.b2.i0=*e* h:5%||5%" {
		t.Fatalf("got %q", got)
	}
}

func TestImageBackgroundFlagAndJSON(t *testing.T) {
	src := "![bg w:50%](a.png) ![w:5](b.png)\n"
	d, err := Parse([]byte(src), Options{SpanMap: true})
	if err != nil {
		t.Fatal(err)
	}
	ims := d.Images()
	if len(ims) != 2 || !ims[0].Background || ims[1].Background {
		t.Fatalf("%+v", ims)
	}
	b, _ := json.Marshal(ims[1])
	if strings.Contains(string(b), "background") {
		t.Errorf("inline image json carries background: %s", b)
	}
	b, _ = json.Marshal(ims[0])
	if !strings.Contains(string(b), `"background":true`) {
		t.Errorf("background json: %s", b)
	}
}

func TestImagesWithoutALabelRangeAreLeftOut(t *testing.T) {
	for _, c := range []struct {
		src  string
		want int // the images listed (ids are counted over all of them)
	}{
		{"![<http://a.b>](x.png)\n", 0},             // no text of its own in the label
		{"![![](q.png)](x.png)\n", 0},               // an image in an image: shared offsets
		{"![a](x.png) ![<http://a.b>](y.png)\n", 1}, // the others stay
		{"![][r]\n\n[r]: a.png\n", 1},
	} {
		checkImages(t, c.src)
		d, err := Parse([]byte(c.src), Options{SpanMap: true})
		if err != nil {
			t.Fatal(err)
		}
		if got := len(d.Images()); got != c.want {
			t.Errorf("%q: %d images, want %d: %+v", c.src, got, c.want, d.Images())
		}
	}
	d, _ := Parse([]byte("![<http://a.b>](x.png) ![b](y.png)\n"), Options{SpanMap: true})
	if im := d.Images(); len(im) != 1 || im[0].ID != "s0.b0.i1" {
		t.Errorf("ids must count the left-out image: %+v", im)
	}
}

func TestRawLabelRange(t *testing.T) {
	for _, c := range []struct {
		src        string
		start, end int
	}{
		{"![<http://a.b>](x.png)\n", -1, -1},
		{"![](x.png)\n", 2, 2},
		{"![a *b*](x.png)\n", 2, 7},
	} {
		d, err := Parse([]byte(c.src), Options{})
		if err != nil {
			t.Fatal(err)
		}
		var img *ast.Image
		_ = ast.Walk(d.doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
			if i, ok := n.(*ast.Image); ok && entering {
				img = i
			}
			return ast.WalkContinue, nil
		})
		a, b := rawLabelRange(img, d.source)
		if a != c.start || b != c.end {
			t.Errorf("%q: %d,%d want %d,%d", c.src, a, b, c.start, c.end)
		}
		if a < 0 && rawLabel(img, d.source) != "" {
			t.Errorf("%q: rawLabel must be empty without a range", c.src)
		}
	}
}

func TestSizeWord(t *testing.T) {
	for _, c := range []struct {
		w    string
		ax   byte
		raw  string
		size string
		ok   bool
	}{
		{"w:400", 'w', "400", "400px", true},
		{"width:50%", 'w', "50%", "50%", true},
		{"h:auto", 'h', "auto", "auto", true},
		{"height:2.5em", 'h', "2.5em", "2.5em", true},
		{"w:", 0, "", "", false},
		{"x:4", 0, "", "", false},
		{"w:4px;", 0, "", "", false},
	} {
		ax, raw, size, ok := SizeWord(c.w)
		if ax != c.ax || raw != c.raw || size != c.size || ok != c.ok {
			t.Errorf("%q: %c %q %q %v", c.w, ax, raw, size, ok)
		}
	}
}

// FuzzImageAltSpans: an image's alt span sits between its brackets inside its
// element's span, and says what the renderer reads.
func FuzzImageAltSpans(f *testing.F) {
	seedDecks(f)
	f.Add("![](a.png)\n")
	f.Add("![w:1 h:2\r\n x](a.png) ![b](c.png)\r\n")
	f.Add("![ref][r]\n\n[r]: a.png\n")
	f.Add("![<a](x.png)\n")
	f.Fuzz(func(t *testing.T, src string) { checkImages(t, src) })
}
