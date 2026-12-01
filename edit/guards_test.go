package edit

import (
	"errors"
	"strings"
	"testing"

	"github.com/go-slides/slides/deck"
)

func TestApplyNoEditsAllocatesNothing(t *testing.T) {
	src := "![](a.png)\n"
	if n := testing.AllocsPerRun(20, func() { _, _ = Apply(src, nil) }); n != 0 {
		t.Errorf("Apply with no edits allocates %v", n)
	}
}

func TestPlanNoOpIsCheaperThanAnEdit(t *testing.T) {
	src := "![w:100 *x*](a.png)\n" // not a plain label, so a real plan verifies
	d := parse(t, src)
	noop := testing.AllocsPerRun(20, func() { _, _ = Plan(src, d, Resize{Image: "s0.b0.i0", Width: px(100)}) })
	real := testing.AllocsPerRun(20, func() { _, _ = Plan(src, d, Resize{Image: "s0.b0.i0", Width: px(200)}) })
	if noop*4 > real {
		t.Errorf("a no-op plan must stop before verifying: %v allocs vs %v", noop, real)
	}
}

func TestStaleSourceTruncatedAfterTheAlt(t *testing.T) {
	d := parse(t, "![](a.png)\n")
	if _, err := Plan("![](a.png", d, Resize{Image: "s0.b0.i0", Width: px(1)}); !errors.Is(err, ErrNoSpanMap) {
		t.Errorf("truncated source: %v", err)
	}
}

// A reference image reads its size from the label, but the label's edit is not
// what the definition says: the plan must be refused, not written.
func TestPlanRefusesWhatDoesNotReadBack(t *testing.T) {
	src := "![a][r]\n\n[r]: x.png\n"
	d := parse(t, src)
	if _, err := Plan(src, d, Resize{Image: "s0.b0.i0", Width: px(5)}); !errors.Is(err, ErrUnsafe) {
		t.Errorf("got %v, want ErrUnsafe", err)
	}
}

func TestImagesErrorsOnBadTemplate(t *testing.T) {
	if _, err := images("{{ if }}\n"); err == nil {
		t.Error("expected a parse error")
	}
}

func TestVerifyRefusals(t *testing.T) {
	src := "![a](x.png)\n"
	d := parse(t, src)
	img := &d.Images()[0]
	var el deck.Element
	for _, e := range d.Elements() {
		if e.ID == img.Element {
			el = e
		}
	}
	good := []TextEdit{{Start: img.Alt[1], End: img.Alt[1], Text: " w:5"}}
	want := map[byte]string{'w': "5px"}
	if err := verify(src, el, img, good, want); err != nil {
		t.Fatalf("good edit: %v", err)
	}
	if err := verify(src, el, img, []TextEdit{{Start: 0, End: 999}}, want); !errors.Is(err, ErrBadEdit) {
		t.Errorf("out of range: %v", err)
	}
	// An edit that makes the element unparsable.
	bad := []TextEdit{{Start: 0, End: 0, Text: "{{ if }}"}}
	if err := verify(src, el, img, bad, want); !errors.Is(err, ErrUnsafe) || !strings.Contains(err.Error(), "edited element does not parse: template: deck:1: missing value for if") {
		t.Errorf("unparsable after: %v", err)
	}
	// An element that was unparsable to begin with.
	broken := "{{ if }}\n"
	bel := deck.Element{Span: [2]int{0, len(broken)}}
	if err := verify(broken, bel, img, nil, want); !errors.Is(err, ErrUnsafe) || !strings.Contains(err.Error(), "the element does not parse: template: deck:1: missing value for if") {
		t.Errorf("unparsable before: %v", err)
	}
}

func im(id string, alt int, w, h string) deck.Image {
	return deck.Image{ID: id, Alt: [2]int{alt, alt}, Width: w, Height: h}
}

func TestCompare(t *testing.T) {
	o := []deck.Image{im("a", 2, "1px", ""), im("b", 20, "", "3px")}
	wantW := map[byte]string{'w': "9px"}
	cases := []struct {
		name string
		o, n []deck.Image
		alt  int
		w, h string
		want map[byte]string
		ok   bool
	}{
		{"good", o, []deck.Image{im("a", 2, "9px", ""), im("b", 20, "", "3px")}, 2, "1px", "", wantW, true},
		{"count more", o, []deck.Image{im("a", 2, "9px", ""), im("b", 20, "", "3px"), im("c", 30, "", "")}, 2, "1px", "", wantW, false},
		{"count fewer", o, []deck.Image{im("a", 2, "9px", "")}, 2, "1px", "", wantW, false},
		{"id", o, []deck.Image{im("a", 2, "9px", ""), im("c", 20, "", "3px")}, 2, "1px", "", wantW, false},
		{"target missing", o, []deck.Image{im("a", 2, "9px", ""), im("b", 20, "", "3px")}, 7, "1px", "", wantW, false},
		{"target size differs", o, []deck.Image{im("a", 2, "9px", ""), im("b", 20, "", "3px")}, 2, "5px", "", wantW, false},
		{"wrong width", o, []deck.Image{im("a", 2, "8px", ""), im("b", 20, "", "3px")}, 2, "1px", "", wantW, false},
		{"wrong height", o, []deck.Image{im("a", 2, "9px", "5px"), im("b", 20, "", "3px")}, 2, "1px", "", map[byte]string{'w': "9px", 'h': "4px"}, false},
		{"height asked, got", o, []deck.Image{im("a", 2, "1px", "4px"), im("b", 20, "", "3px")}, 2, "1px", "", map[byte]string{'h': "4px"}, true},
		{"width moved unasked", o, []deck.Image{im("a", 2, "9px", ""), im("b", 20, "", "3px")}, 2, "1px", "", map[byte]string{'h': ""}, false},
		{"height moved unasked", o, []deck.Image{im("a", 2, "9px", "4px"), im("b", 20, "", "3px")}, 2, "1px", "", wantW, false},
		{"other width moved", o, []deck.Image{im("a", 2, "9px", ""), im("b", 20, "7px", "3px")}, 2, "1px", "", wantW, false},
		{"other height moved", o, []deck.Image{im("a", 2, "9px", ""), im("b", 20, "", "7px")}, 2, "1px", "", wantW, false},
	}
	for _, c := range cases {
		err := compare(c.o, c.n, c.alt, c.w, c.h, c.want)
		if (err == nil) != c.ok || (err != nil && !errors.Is(err, ErrUnsafe)) {
			t.Errorf("%s: %v, want ok=%v", c.name, err, c.ok)
		}
	}
}
