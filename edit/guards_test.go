package edit

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf16"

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

// The inverse's UTF-16 offsets are those of the edited text, astral characters
// before and between the edits included.
func TestInverseUTF16(t *testing.T) {
	src := "a\U0001F600bécd\U0001F600ef"
	edits := []TextEdit{
		{Start: len("a\U0001F600"), End: len("a\U0001F600b"), Text: "XYZ"},
		{Start: len("a\U0001F600béc"), End: len("a\U0001F600bécd\U0001F600"), Text: "\U0001F601"},
	}
	edited, err := Apply(src, edits)
	if err != nil {
		t.Fatal(err)
	}
	inv, err := Inverse(src, edits)
	if err != nil {
		t.Fatal(err)
	}
	if back, _ := Apply(edited, inv); back != src {
		t.Fatalf("inverse does not undo: %q", back)
	}
	for i, e := range inv {
		s16 := len(utf16.Encode([]rune(edited[:e.Start])))
		e16 := len(utf16.Encode([]rune(edited[:e.End])))
		if e.StartUTF16 != s16 || e.EndUTF16 != e16 {
			t.Errorf("edit %d: %d-%d, want %d-%d", i, e.StartUTF16, e.EndUTF16, s16, e16)
		}
	}
	if inv[0].StartUTF16 != 3 {
		t.Errorf("first start %d, want 3", inv[0].StartUTF16)
	}
}

// A reference image whose label ends the file, or is followed by something
// that is not '(' and still looks like the end of a destination: refused.
func TestPlanLabelNotFollowedByADestination(t *testing.T) {
	for _, src := range []string{"[a]: x.png\n\n![a]", "[a]: x.png\n\n![a]xy)"} {
		d := parse(t, src)
		if len(d.Images()) != 1 {
			t.Fatalf("%q: %d images", src, len(d.Images()))
		}
		if _, err := Plan(src, d, Resize{Image: d.Images()[0].ID, Width: px(5)}); !errors.Is(err, ErrUnsafe) {
			t.Errorf("%q: got %v, want ErrUnsafe", src, err)
		}
	}
}

func TestImagesErrorsOnBadTemplate(t *testing.T) {
	if _, err := images(brokenText, deck.Options{SpanMap: true}); err == nil {
		t.Error("expected a parse error")
	}
}

// brokenText does not parse even with templates off: its kinds are neither a mapping nor files.
const brokenText = "---\nkinds: 5\n---\n"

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
	po := d.VerifyOptions()
	if err := verify(src, po, el, img, good, want); err != nil {
		t.Fatalf("good edit: %v", err)
	}
	if err := verify(src, po, el, img, []TextEdit{{Start: 0, End: 999}}, want); !errors.Is(err, ErrBadEdit) {
		t.Errorf("out of range: %v", err)
	}
	// An edit that makes the element unparsable: a fixed refusal, no parser text.
	bad := []TextEdit{{Start: 0, End: 0, Text: brokenText}}
	if err := verify(src, po, el, img, bad, want); err != ErrUnsafe {
		t.Errorf("unparsable after: %v", err)
	}
	// An element that was unparsable to begin with.
	bel := deck.Element{Span: [2]int{0, len(brokenText)}}
	if err := verify(brokenText, po, bel, img, nil, want); err != ErrUnsafe {
		t.Errorf("unparsable before: %v", err)
	}
}

// The check parses the element again with templates OFF and no disk: a deck
// with template: false leaves {{ }} as text, and nothing in it may run, nor
// its output come back in an error. The secrets are fakes.
func TestVerifyRunsNoTemplateAndReadsNoFile(t *testing.T) {
	dir := t.TempDir()
	pointer := filepath.Join(dir, "pointer.txt")
	if err := os.WriteFile(pointer, []byte("FAKESECRET-no-such-file"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GS_FAKE_SECRET", "FAKEENV-no-such-file")
	for _, label := range []string{
		`{{ include (include "` + pointer + `") }} *y*`,
		`{{ include (env "GS_FAKE_SECRET") }} *y*`,
	} {
		src := "---\ntemplate: false\n---\n\n![" + label + "](a.png)\n"
		d := parse(t, src)
		ims := d.Images()
		if len(ims) != 1 {
			t.Fatalf("%q: %d images", label, len(ims))
		}
		_, err := Plan(src, d, Resize{Image: ims[0].ID, Width: px(10)})
		if err != nil && (strings.Contains(err.Error(), "FAKE") || strings.Contains(err.Error(), "no-such-file")) {
			t.Errorf("the error carries what a template read: %v", err)
		}
		po := d.VerifyOptions()
		if !po.NoTemplate || po.FS == nil {
			t.Errorf("verify options %+v", po)
		}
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
