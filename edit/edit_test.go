package edit

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-slides/slides/deck"
)

func parse(t testing.TB, src string) *deck.Deck {
	t.Helper()
	d, err := deck.Parse([]byte(src), deck.Options{SpanMap: true})
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	return d
}

func resize(t *testing.T, src, id string, w, h *Dim) (string, []TextEdit, error) {
	t.Helper()
	d := parse(t, src)
	es, err := Plan(src, d, Resize{Image: id, Width: w, Height: h})
	if err != nil {
		return "", nil, err
	}
	out, err := Apply(src, es)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	return out, es, nil
}

func px(v float64) *Dim  { return &Dim{Value: v, Unit: Px} }
func pct(v float64) *Dim { return &Dim{Value: v, Unit: Pct} }

func TestResizeTable(t *testing.T) {
	cases := []struct {
		name, src, id string
		w, h          *Dim
		want          string
	}{
		{"insert into empty alt", "![](a.png)\n", "s0.b0.i0", px(400), nil, "![w:400](a.png)\n"},
		{"insert after words", "# T\n\n![A diagram](a.png)\n", "s0.b1.i0", px(400), nil, "# T\n\n![A diagram w:400](a.png)\n"},
		{"insert both", "![x](a.png)", "s0.b0.i0", px(400), px(300), "![x w:400 h:300](a.png)"},
		{"replace keeps spacing and order", "![h:10  w:20   cap](a.png)", "s0.b0.i0", px(400), nil, "![h:10  w:400   cap](a.png)"},
		{"keeps the long key and its unit", "![width:400px](a.png)", "s0.b0.i0", px(500), nil, "![width:500px](a.png)"},
		{"unit-less stays unit-less", "![w:400](a.png)", "s0.b0.i0", px(500), nil, "![w:500](a.png)"},
		{"last keyword wins", "![w:1 w:2](a.png)", "s0.b0.i0", px(9), nil, "![w:1 w:9](a.png)"},
		{"percent on a background", "![bg](a.png)", "s0.b0.i0", pct(50), nil, "![bg w:50%](a.png)"},
		{"from percent to px", "![w:50%](a.png)", "s0.b0.i0", px(300), nil, "![w:300](a.png)"},
		{"from em to px", "![w:2em](a.png)", "s0.b0.i0", px(300), nil, "![w:300](a.png)"},
		{"from auto", "![h:auto](a.png)", "s0.b0.i0", nil, px(80), "![h:80](a.png)"},
		{"rounds", "![](a.png)", "s0.b0.i0", px(399.6), nil, "![w:400](a.png)"},
		{"second image", "![a](x.png) and ![b](y.png)", "s0.b0.i1", px(10), nil, "![a](x.png) and ![b w:10](y.png)"},
		{"in a list", "- one\n- ![](a.png)\n", "s0.b0.i0", px(10), nil, "- one\n- ![w:10](a.png)\n"},
		{"crlf", "# T\r\n\r\n![x](a.png)\r\n", "s0.b1.i0", px(10), nil, "# T\r\n\r\n![x w:10](a.png)\r\n"},
		{"front matter", "---\ntheme: x\n---\n\n![](a.png)\n", "s0.b0.i0", px(10), nil, "---\ntheme: x\n---\n\n![w:10](a.png)\n"},
		{"second slide", "# A\n\n---\n\n![](a.png)\n", "s1.b0.i0", px(10), nil, "# A\n\n---\n\n![w:10](a.png)\n"},
		{"background keeps its words", "![bg right:40% w:200](a.png)", "s0.b0.i0", px(300), nil, "![bg right:40% w:300](a.png)"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, _, err := resize(t, c.src, c.id, c.w, c.h)
			if err != nil {
				t.Fatal(err)
			}
			if got != c.want {
				t.Errorf("got %q want %q", got, c.want)
			}
		})
	}
}

// The inline form that fails to parse falls back to a shortcut reference: the
// image then is not the one the plan was made for. Each of these was planned as
// an insertion and read back as no image at all.
func TestPlanRefusesInlineFormThatFallsBack(t *testing.T) {
	for _, src := range []string{
		"![pic](a b)\n\n[pic]: a.png\n",
		"![w:100](a b)\n\n[w:100]: a.png\n",
		"![w:100](x\n\n[w:100]: a.png\n",
	} {
		d := parse(t, src)
		ims := d.Images()
		if len(ims) == 0 {
			continue // no image to plan for: nothing to go wrong
		}
		es, err := Plan(src, d, Resize{Image: ims[0].ID, Width: px(200)})
		if err != nil {
			continue
		}
		out, _ := Apply(src, es)
		if d2 := parse(t, out); len(d2.Images()) != len(ims) {
			t.Errorf("%q: %d images -> %d after %q", src, len(ims), len(d2.Images()), out)
		}
	}
}

// plainLabel skips verification: true for plain words, false for anything that
// could open or close a construct, and for a reference image.
func TestPlainLabel(t *testing.T) {
	for _, c := range []struct {
		src  string
		want bool
	}{
		{"![w:100 a-b 1.5](a.png)", true},
		{"![w:100 *x*](a.png)", false},
		{"![w:100 `x`](a.png)", false},
		{"![w:100 x\ty](a.png)", false},
		{"![bg w:50% x](a.png)", true},
		{"![w:100][r]\n\n[r]: a.png\n", false},
		{"![w:100](a b)\n\n[w:100]: a.png\n", false},
		{"![w:100](x\n", false},
		{"![w:100](a.png \"t\")\n", false},
		{"![w:100]()\n", false},
	} {
		d := parse(t, c.src)
		if len(d.Images()) == 0 {
			if c.want {
				t.Errorf("%q: no image", c.src)
			}
			continue
		}
		img := d.Images()[0]
		a0, a1 := img.Alt[0], img.Alt[1]
		if got := plainLabel(c.src, a0, a1, words(c.src, a0, a1)); got != c.want {
			t.Errorf("%q: %v, want %v", c.src, got, c.want)
		}
	}
}

func TestResizeInlinePercentRefused(t *testing.T) {
	for _, src := range []string{"![](a.png)", "![w:40%](a.png)", "![x *y*](a.png)"} {
		if _, es, err := resize(t, src, "s0.b0.i0", pct(50), nil); !errors.Is(err, ErrUnsupported) || len(es) != 0 {
			t.Errorf("%q: %v %v, want ErrUnsupported", src, es, err)
		}
	}
	// the percentage it already has is no change, so nothing is refused
	if _, es, err := resize(t, "![w:50%](a.png)", "s0.b0.i0", pct(50), nil); err != nil || len(es) != 0 {
		t.Errorf("same percent: %v %v, want an empty plan", es, err)
	}
}

func TestResizeNoOpWritesNothing(t *testing.T) {
	for _, src := range []string{
		"![w:400](a.png)", "![width:400px](a.png)", "![w:400px h:300](a.png)", "![bg w:50%](a.png)",
	} {
		w := px(400)
		if strings.Contains(src, "%") {
			w = pct(50)
		}
		_, es, err := resize(t, src, "s0.b0.i0", w, nil)
		if err != nil || len(es) != 0 {
			t.Errorf("%q: edits %v err %v, want none", src, es, err)
		}
	}
	if _, es, err := resize(t, "![](a.png)", "s0.b0.i0", nil, nil); err != nil || es != nil {
		t.Errorf("no axis: %v %v", es, err)
	}
}

func TestResizeRefusals(t *testing.T) {
	d := parse(t, "![](a.png)\n")
	for _, c := range []struct {
		name string
		op   Resize
		want error
	}{
		{"no such image", Resize{Image: "s0.b0.i5", Width: px(1)}, ErrNoTarget},
		{"nonsense id", Resize{Image: "", Width: px(1)}, ErrNoTarget},
		{"zero", Resize{Image: "s0.b0.i0", Width: px(0)}, ErrBadSize},
		{"negative", Resize{Image: "s0.b0.i0", Height: px(-3)}, ErrBadSize},
		{"huge", Resize{Image: "s0.b0.i0", Width: px(1e9)}, ErrBadSize},
		{"huge percent", Resize{Image: "s0.b0.i0", Width: pct(1e6)}, ErrBadSize},
		{"nan", Resize{Image: "s0.b0.i0", Width: px(nan())}, ErrBadSize},
		{"unit", Resize{Image: "s0.b0.i0", Width: &Dim{Value: 1, Unit: "em"}}, ErrBadSize},
	} {
		if _, err := Plan("![](a.png)\n", d, c.op); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", c.name, err, c.want)
		}
	}
	nospan, err := deck.Parse([]byte("![](a.png)\n"), deck.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Plan("![](a.png)\n", nospan, Resize{Image: "s0.b0.i0", Width: px(1)}); !errors.Is(err, ErrNoSpanMap) {
		t.Errorf("no span map: %v", err)
	}
	if _, err := Plan("", nil, Resize{}); !errors.Is(err, ErrNoSpanMap) {
		t.Errorf("nil deck: %v", err)
	}
	// A source that is not the deck's: the brackets are not where the map says.
	if _, err := Plan("xxxxxxxxxxxxxxxx", d, Resize{Image: "s0.b0.i0", Width: px(1)}); !errors.Is(err, ErrNoSpanMap) {
		t.Errorf("stale source: %v", err)
	}
}

func nan() float64 { var z float64; return z / z }

func TestResizeTemplatedElementIsLocked(t *testing.T) {
	src := "---\ndata:\n  xs: [1, 2]\n---\n# T\n\n{{ range .xs }}\n![](a.png)\n\n{{ end }}\n\n![](b.png)\n"
	d, err := deck.Parse([]byte(src), deck.Options{SpanMap: true})
	if err != nil {
		t.Fatal(err)
	}
	locked := 0
	for _, e := range d.Elements() {
		if e.Lock == deck.Templated {
			locked++
			if _, err := Plan(src, d, Resize{Image: e.ID + ".i0", Width: px(1)}); !errors.Is(err, ErrLocked) {
				t.Errorf("%s: got %v, want ErrLocked", e.ID, err)
			}
		}
	}
	if locked != 2 {
		t.Fatalf("%d templated elements, want 2 (the repeated image)", locked)
	}
	// The literal image after the template stays editable.
	last := d.Elements()[len(d.Elements())-1]
	es, err := Plan(src, d, Resize{Image: last.ID + ".i0", Width: px(7)})
	if err != nil || len(es) != 1 {
		t.Fatalf("literal image after the template: %v %v", es, err)
	}
	out, _ := Apply(src, es)
	if !strings.HasSuffix(out, "![w:7](b.png)\n") {
		t.Errorf("got %q", out)
	}
}

func TestApplyAndInverseValidate(t *testing.T) {
	for _, es := range [][]TextEdit{
		{{Start: 2, End: 1}},
		{{Start: 0, End: 9}},
		{{Start: -1, End: 0}},
		{{Start: 2, End: 3}, {Start: 1, End: 2}},
		{{Start: 0, End: 3}, {Start: 2, End: 4}},
	} {
		if _, err := Apply("abcd", es); !errors.Is(err, ErrBadEdit) {
			t.Errorf("Apply %v: %v", es, err)
		}
		if _, err := Inverse("abcd", es); !errors.Is(err, ErrBadEdit) {
			t.Errorf("Inverse %v: %v", es, err)
		}
	}
	got, err := Apply("abcd", []TextEdit{{Start: 1, End: 1, Text: "X"}, {Start: 1, End: 1, Text: "Y"}, {Start: 2, End: 4}})
	if err != nil || got != "aXYb" {
		t.Errorf("got %q %v", got, err)
	}
	inv, _ := Inverse("abcd", []TextEdit{{Start: 1, End: 1, Text: "X"}, {Start: 1, End: 1, Text: "Y"}, {Start: 2, End: 4}})
	if back, _ := Apply(got, inv); back != "abcd" {
		t.Errorf("inverse gave %q", back)
	}
	if got, err := Apply("abcd", nil); err != nil || got != "abcd" {
		t.Errorf("empty: %q %v", got, err)
	}
}

// seedDecks are decks with images: inline ones and every examples/ deck.
func seedDecks() []string {
	seeds := []string{
		"![](a.png)\n",
		"# T\n\n![A diagram w:400](a.png)\n",
		"![h:10  w:20   cap](a.png) text ![b](b.png)\n",
		"- one\n- ![x](a.png)\n",
		"# A\n\n---\n\n![bg right:40% w:200](a.png)\n",
		"![width:400px height:50%](a.png)\r\n\r\ntext\r\n",
		"---\ntheme: x\n---\n\n![ ](a.png)\n",
		"> ![q w:1](a.png)\n",
		"![*em* w:3 `c`](a.png)\n",
		"![w:50% h:auto](a.png)",
	}
	files, _ := filepath.Glob("../examples/*/deck.md")
	for _, f := range files {
		if b, err := os.ReadFile(f); err == nil {
			seeds = append(seeds, string(b))
		}
	}
	return seeds
}

// gesture builds a resize from fuzzer arguments: which image, and the sizes.
func gesture(d *deck.Deck, pick uint8, w, h float64, mask, unit uint8) (deck.Image, Resize, bool) {
	imgs := d.Images()
	if len(imgs) == 0 {
		return deck.Image{}, Resize{}, false
	}
	img := imgs[int(pick)%len(imgs)]
	u := Px
	if unit%2 == 1 {
		u = Pct
	}
	op := Resize{Image: img.ID}
	if mask&1 != 0 {
		op.Width = &Dim{Value: w, Unit: u}
	}
	if mask&2 != 0 {
		op.Height = &Dim{Value: h, Unit: u}
	}
	return img, op, true
}

func addSeeds(f *testing.F) {
	for _, s := range seedDecks() {
		f.Add(s, uint8(0), 400.0, 300.0, uint8(3), uint8(0))
		f.Add(s, uint8(1), 50.4, 7.0, uint8(1), uint8(1))
		f.Add(s, uint8(2), 1.0, 99999.0, uint8(2), uint8(0))
	}
}

func opts() deck.Options { return deck.Options{SpanMap: true} }

// FuzzGestureIsLocal: law 2. Every byte outside the image's alternative text is
// identical after the edit, and the edits stay inside it.
func FuzzGestureIsLocal(f *testing.F) {
	addSeeds(f)
	f.Fuzz(func(t *testing.T, src string, pick uint8, w, h float64, mask, unit uint8) {
		d, err := deck.Parse([]byte(src), opts())
		if err != nil {
			return
		}
		img, op, ok := gesture(d, pick, w, h, mask, unit)
		if !ok {
			return
		}
		es, err := Plan(src, d, op)
		if err != nil {
			return
		}
		for _, e := range es {
			if e.Start < img.Alt[0] || e.End > img.Alt[1] {
				t.Fatalf("edit [%d,%d) leaves the alt [%d,%d)\nsrc %q", e.Start, e.End, img.Alt[0], img.Alt[1], src)
			}
		}
		out, err := Apply(src, es)
		if err != nil {
			t.Fatalf("apply: %v", err)
		}
		tail := len(src) - img.Alt[1]
		if out[:img.Alt[0]] != src[:img.Alt[0]] || out[len(out)-tail:] != src[img.Alt[1]:] {
			t.Fatalf("bytes outside the alt changed\nsrc %q\nout %q", src, out)
		}
	})
}

// FuzzGestureDoesWhatItSays: law 3. The deck read back from the edited file has
// the asked size on the asked axes, and every other image size as before.
func FuzzGestureDoesWhatItSays(f *testing.F) {
	addSeeds(f)
	f.Add("![pic](a b)\n", uint8(0), 200.0, 0.0, uint8(5), uint8(0))
	f.Add("![w:100](x\n", uint8(0), 200.0, 0.0, uint8(5), uint8(0))
	f.Fuzz(func(t *testing.T, src string, pick uint8, w, h float64, mask, unit uint8) {
		d, err := deck.Parse([]byte(src), opts())
		if err != nil {
			return
		}
		if mask&4 != 0 {
			// a reference definition named like each label: an inline form that
			// fails to parse falls back to a shortcut reference to it
			for _, im := range d.Images() {
				if a0, a1 := im.Alt[0], im.Alt[1]; a0 <= a1 && a1 <= len(src) && !strings.ContainsAny(src[a0:a1], "[]\n") {
					src += "\n[" + src[a0:a1] + "]: a.png\n"
				}
			}
			if d, err = deck.Parse([]byte(src), opts()); err != nil {
				return
			}
		}
		img, op, ok := gesture(d, pick, w, h, mask, unit)
		if !ok {
			return
		}
		es, err := Plan(src, d, op)
		if err != nil || len(es) == 0 {
			return
		}
		out, _ := Apply(src, es)
		d2, err := deck.Parse([]byte(out), opts())
		if err != nil {
			t.Fatalf("the edited file no longer parses: %v\nsrc %q\nout %q", err, src, out)
		}
		before, after := d.Images(), d2.Images()
		if len(before) != len(after) {
			t.Fatalf("image count %d -> %d\nsrc %q\nout %q", len(before), len(after), src, out)
		}
		for i := range before {
			b, a := before[i], after[i]
			if b.ID != a.ID {
				t.Fatalf("ids moved: %s -> %s\nsrc %q\nout %q", b.ID, a.ID, src, out)
			}
			wantW, wantH := b.Width, b.Height
			if b.ID == img.ID {
				if op.Width != nil {
					wantW, _, _ = op.Width.size()
				}
				if op.Height != nil {
					wantH, _, _ = op.Height.size()
				}
			}
			if a.Width != wantW || a.Height != wantH {
				t.Fatalf("%s reads %q x %q, want %q x %q\nsrc %q\nout %q", b.ID, a.Width, a.Height, wantW, wantH, src, out)
			}
		}
	})
}

// FuzzGestureInverse: laws 4 and 5. Undoing restores the bytes; repeating the
// gesture on the result plans nothing (a no-op writes nothing).
func FuzzGestureInverse(f *testing.F) {
	addSeeds(f)
	f.Fuzz(func(t *testing.T, src string, pick uint8, w, h float64, mask, unit uint8) {
		d, err := deck.Parse([]byte(src), opts())
		if err != nil {
			return
		}
		_, op, ok := gesture(d, pick, w, h, mask, unit)
		if !ok {
			return
		}
		es, err := Plan(src, d, op)
		if err != nil {
			return
		}
		out, err := Apply(src, es)
		if err != nil {
			t.Fatal(err)
		}
		inv, err := Inverse(src, es)
		if err != nil {
			t.Fatal(err)
		}
		back, err := Apply(out, inv)
		if err != nil || back != src {
			t.Fatalf("undo gave %q (%v), want %q", back, err, src)
		}
		if len(es) == 0 && out != src {
			t.Fatal("no edits but the text changed")
		}
		d2, err := deck.Parse([]byte(out), opts())
		if err != nil {
			return
		}
		again, err := Plan(out, d2, op)
		if err == nil && len(again) != 0 {
			t.Fatalf("repeating the gesture plans %v\nsrc %q\nout %q", again, src, out)
		}
	})
}
