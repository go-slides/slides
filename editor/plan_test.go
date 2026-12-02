package editor

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/go-slides/slides/edit"
)

const planDeck = "---\nslides: true\n---\n\n# One\n\n![pic w:100](a.png)\n\n---\n\n# Two\n\n![](b.png) ![bg](c.png)\n"

func apply(t testing.TB, src string, edits []edit.TextEdit) string {
	t.Helper()
	out, err := edit.Apply(src, edits)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestRenderExposesElements(t *testing.T) {
	r := Render(req(planDeck, nil))
	if len(r.Diagnostics) != 0 {
		t.Fatalf("diagnostics %+v", r.Diagnostics)
	}
	var ids []string
	for _, e := range r.Elements {
		ids = append(ids, e.ID)
		if got := planDeck[e.Span[0]:e.Span[1]]; got == "" {
			t.Errorf("%s: empty span", e.ID)
		}
	}
	if strings.Join(ids, " ") != "s0.b0 s0.b1 s1.b0 s1.b1" {
		t.Fatalf("elements %v", ids)
	}
	if len(r.Images) != 3 || r.Images[0].ID != "s0.b1.i0" || r.Images[0].Width != "100px" || !r.Images[2].Background {
		t.Fatalf("images %+v", r.Images)
	}
	// ids are stable: an edit inside slide 1 leaves the ids of slide 0 alone
	r2 := Render(req(strings.Replace(planDeck, "# Two", "# Two, longer title", 1), nil))
	if len(r2.Elements) != 4 || r2.Elements[1].ID != r.Elements[1].ID || r2.Images[0].ID != r.Images[0].ID {
		t.Fatalf("ids moved: %+v", r2.Elements)
	}
	// plain data for a JS host: lists, never null; no elements on an error
	b, err := json.Marshal(Render(req("---\nslides: true\n---\n{{ nope }}", nil)))
	if err != nil || !strings.Contains(string(b), `"elements":[]`) || !strings.Contains(string(b), `"images":[]`) {
		t.Fatalf("%s %v", b, err)
	}
	b, _ = json.Marshal(r.Images[0])
	if string(b) != `{"id":"s0.b1.i0","element":"s0.b1","alt":[`+itoa(r.Images[0].Alt[0])+`,`+itoa(r.Images[0].Alt[1])+`],"altUtf16":[`+itoa(r.Images[0].AltUTF16[0])+`,`+itoa(r.Images[0].AltUTF16[1])+`],"width":"100px"}` {
		t.Fatalf("image json %s", b)
	}
}

// planOf plans g against src as a host does: with the digest of the render the
// id was read from.
func planOf(src string, g Gesture) PlanResult {
	g.Digest = Digest(req(src, nil))
	return Plan(req(src, nil), g)
}

func TestPlanRefusesAStaleGesture(t *testing.T) {
	g := Gesture{Op: "resize", ID: "s0.b1.i0", Width: &Size{Value: 320}, Digest: Render(req(planDeck, nil)).Digest}
	if p := Plan(req(planDeck, nil), g); p.Error != "" || len(p.Edits) == 0 {
		t.Fatalf("fresh: %+v", p)
	}
	// the ids are those of another text: one more image first, same id
	other := strings.Replace(planDeck, "# One", "# One\n\n![](z.png)", 1)
	p := Plan(req(other, nil), g)
	if p.Code != "stale" || len(p.Edits) != 0 || p.Edits == nil {
		t.Fatalf("stale: %+v", p)
	}
	g.Digest = ""
	if p := Plan(req(planDeck, nil), g); p.Code != "stale" {
		t.Fatalf("no digest: %+v", p)
	}
}

// The ids depend on the project's files as well as on the deck's text: a
// change in any of them, or in the path or NoConfig, changes the digest.
func TestDigestCoversWhatTheIdsAreMadeFrom(t *testing.T) {
	base := req(planDeck, map[string]string{path("slides.hcl"): "a = 1\n", path("inc.md"): "x"})
	base.Dirs = map[string][]string{path(): {"inc.md", "sub/"}}
	d0 := Digest(base)
	if d0 != Digest(base) {
		t.Fatal("not deterministic")
	}
	change := map[string]func(r *Request){
		"source":   func(r *Request) { r.Source += " " },
		"path":     func(r *Request) { r.Path = path("other.md") },
		"noconfig": func(r *Request) { r.NoConfig = true },
		"project":  func(r *Request) { r.Files = map[string]string{path("slides.hcl"): "a = 2\n", path("inc.md"): "x"} },
		"include":  func(r *Request) { r.Files = map[string]string{path("slides.hcl"): "a = 1\n", path("inc.md"): "y"} },
		"newfile": func(r *Request) {
			r.Files = map[string]string{path("slides.hcl"): "a = 1\n", path("inc.md"): "x", path("n"): ""}
		},
		"listing": func(r *Request) { r.Dirs = map[string][]string{path(): {"inc.md", "sub/", "new.md"}} },
	}
	for name, f := range change {
		r := base
		f(&r)
		if Digest(r) == d0 {
			t.Errorf("%s: the digest did not change", name)
		}
	}
	// what does not shift ids does not count
	r := base
	r.Lang, r.HTML = "fr", true
	if Digest(r) != d0 {
		t.Error("Lang and HTML must not change the digest")
	}
	// a gesture read against one project file is stale against another
	r = req(planDeck, map[string]string{path("slides.hcl"): "lang = \"fr\"\n"})
	g := Gesture{Op: "resize", ID: "s0.b1.i0", Width: &Size{Value: 5}, Digest: Digest(req(planDeck, map[string]string{path("slides.hcl"): "lang = \"en\"\n"}))}
	if p := Plan(r, g); p.Code != "stale" {
		t.Errorf("%+v", p)
	}
}

// A template can move the ids with what it reads outside the request (env,
// now): the digest follows the layout, so the gesture is stale, and the image
// the user dragged is not the one rewritten.
func TestDigestFollowsTheLayoutNotOnlyTheInputs(t *testing.T) {
	src := "---\nslides: true\n---\n\n{{ if env \"REV137\" }}\n# extra\n\n{{ end }}\n![w:1](a.png)\n\n![w:2](b.png)\n"
	r := Render(req(src, nil))
	if len(r.Images) != 2 || r.Images[1].ID != "s0.b1.i0" {
		t.Fatalf("images %+v diagnostics %+v", r.Images, r.Diagnostics)
	}
	if got := Digest(req(src, nil)); got != r.Digest {
		t.Fatalf("Digest %q, Result.Digest %q", got, r.Digest)
	}
	t.Setenv("REV137", "1")
	r2 := Render(req(src, nil))
	if r2.Images[0].ID != "s0.b1.i0" || r2.Digest == r.Digest {
		t.Fatalf("ids %+v, digests %q %q", r2.Images, r.Digest, r2.Digest)
	}
	g := Gesture{Op: "resize", ID: "s0.b1.i0", Digest: r.Digest, Width: &Size{Value: 9}}
	if p := Plan(req(src, nil), g); p.Code != "stale" || len(p.Edits) != 0 {
		t.Fatalf("%+v", p)
	}
	g.Digest = r2.Digest
	if p := Plan(req(src, nil), g); p.Error != "" || len(p.Edits) == 0 {
		t.Fatalf("fresh: %+v", p)
	}
}

// hashInputs is the digest of the request's inputs alone, without a parse.
func hashInputs(r Request) string { return digestOf(r, nil) }

func TestDigestInputsSeeNoConfig(t *testing.T) {
	r := req(planDeck, nil)
	n := r
	n.NoConfig = true
	if hashInputs(r) == hashInputs(n) {
		t.Error("NoConfig does not change the inputs' digest")
	}
}

// Hashing a file does not copy it.
func TestDigestDoesNotCopyFiles(t *testing.T) {
	big := strings.Repeat("x", 4<<20)
	r := req(planDeck, map[string]string{path("big.bin"): big})
	small := req(planDeck, map[string]string{path("big.bin"): "x"})
	diff := testing.AllocsPerRun(5, func() { hashInputs(r) }) - testing.AllocsPerRun(5, func() { hashInputs(small) })
	if diff != 0 {
		t.Errorf("a 4 MiB file costs %v more allocations", diff)
	}
	var m1, m2 runtime.MemStats
	runtime.ReadMemStats(&m1)
	hashInputs(r)
	runtime.ReadMemStats(&m2)
	if got := m2.TotalAlloc - m1.TotalAlloc; got > 1<<20 {
		t.Errorf("hashing a 4 MiB file allocated %d bytes", got)
	}
}

func BenchmarkDigestInputs(b *testing.B) {
	r := req(planDeck, map[string]string{path("big.bin"): strings.Repeat("x", 4<<20)})
	b.ReportAllocs()
	for b.Loop() {
		hashInputs(r)
	}
}

// A template in a label of a deck that has them off is text: the check of a
// plan must not run it, and nothing it would read may come back. Fake secrets.
func TestPlanLeaksNothingATemplateReads(t *testing.T) {
	pointer := filepath.Join(t.TempDir(), "pointer.txt")
	if err := os.WriteFile(pointer, []byte("FAKESECRET-no-such-file"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GS_FAKE_SECRET", "FAKEENV-no-such-file")
	for _, label := range []string{
		`{{ include (include "` + pointer + `") }} *y*`,
		`{{ include (env "GS_FAKE_SECRET") }} *y*`,
	} {
		src := "---\nslides: true\ntemplate: false\n---\n\n![" + label + "](a.png)\n"
		for _, w := range []float64{10, 20} {
			p := planOf(src, Gesture{Op: "resize", ID: "s0.b0.i0", Width: &Size{Value: w}})
			b, _ := json.Marshal(p)
			if strings.Contains(string(b), "FAKE") || strings.Contains(string(b), "no-such-file") {
				t.Errorf("the plan carries what a template read: %s", b)
			}
		}
	}
}

// The messages of a refusal are fixed, and the edits carry UTF-16 offsets.
func TestPlanFixedMessagesAndUTF16(t *testing.T) {
	src := "---\nslides: true\n---\n\n# café \U0001F600\n\n![pic](a.png)\n"
	p := planOf(src, Gesture{Op: "resize", ID: "s0.b1.i0", Width: &Size{Value: 7}})
	if p.Error != "" || len(p.Edits) != 1 {
		t.Fatalf("%+v", p)
	}
	e := p.Edits[0]
	if want := len(utf16.Encode([]rune(src[:e.Start]))); e.StartUTF16 != want || e.StartUTF16 >= e.Start {
		t.Errorf("start %d utf16 %d want %d", e.Start, e.StartUTF16, want)
	}
	if want := len(utf16.Encode([]rune(src[:e.End]))); e.EndUTF16 != want {
		t.Errorf("end %d utf16 %d want %d", e.End, e.EndUTF16, want)
	}
	// undo: the inverse applies to the EDITED text, and carries its UTF-16 offsets
	edited := apply(t, src, p.Edits)
	inv, err := edit.Inverse(src, p.Edits)
	if err != nil || len(inv) != 1 {
		t.Fatalf("inverse %v %v", inv, err)
	}
	if want := len(utf16.Encode([]rune(edited[:inv[0].Start]))); inv[0].StartUTF16 != want || inv[0].StartUTF16 >= inv[0].Start {
		t.Errorf("inverse start %d utf16 %d want %d", inv[0].Start, inv[0].StartUTF16, want)
	}
	if want := len(utf16.Encode([]rune(edited[:inv[0].End]))); inv[0].EndUTF16 != want {
		t.Errorf("inverse end %d utf16 %d want %d", inv[0].End, inv[0].EndUTF16, want)
	}
	for _, g := range []Gesture{
		{Op: "spin", ID: "x"},
		{Op: "resize", ID: "x", Width: &Size{Value: 1, Unit: "SECRET-unit"}},
	} {
		p := planOf(src, g)
		if p.Code != "bad-request" || strings.Contains(p.Error, "spin") || strings.Contains(p.Error, "SECRET") {
			t.Errorf("%+v", p)
		}
	}
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

func TestPlanResizeEndToEnd(t *testing.T) {
	p := planOf(planDeck, Gesture{Op: "resize", ID: "s0.b1.i0", Width: &Size{Value: 320}, Height: &Size{Value: 200, Unit: "px"}})
	if p.Error != "" || len(p.Edits) == 0 {
		t.Fatalf("%+v", p)
	}
	out := apply(t, planDeck, p.Edits)
	if want := strings.Replace(planDeck, "![pic w:100](a.png)", "![pic w:320 h:200](a.png)", 1); out != want {
		t.Fatalf("got %q", out)
	}
	// what the preview then shows is what was asked
	r := Render(req(out, nil))
	if r.Images[0].Width != "320px" || r.Images[0].Height != "200px" || !strings.Contains(r.HTML, "width:320px;height:200px;") {
		t.Fatalf("render %+v", r.Images[0])
	}
	// undo restores the bytes
	inv, err := edit.Inverse(planDeck, p.Edits)
	if err != nil || apply(t, out, inv) != planDeck {
		t.Fatalf("inverse: %v", err)
	}
	// the same gesture again plans nothing
	if again := planOf(out, Gesture{Op: "resize", ID: "s0.b1.i0", Width: &Size{Value: 320}}); again.Error != "" || len(again.Edits) != 0 {
		t.Fatalf("no-op: %+v", again)
	}
}

func TestPlanPercent(t *testing.T) {
	// an inline image ignores a percentage: refused, not written and ignored
	p := planOf(planDeck, Gesture{Op: "resize", ID: "s0.b1.i0", Width: &Size{Value: 50, Unit: "%"}})
	if p.Code != "unsupported" || len(p.Edits) != 0 {
		t.Fatalf("inline: %+v", p)
	}
	// a background image takes it, and the preview shows it
	p = planOf(planDeck, Gesture{Op: "resize", ID: "s1.b1.i1", Width: &Size{Value: 50, Unit: "%"}})
	if p.Error != "" || len(p.Edits) == 0 {
		t.Fatalf("background: %+v", p)
	}
	out := apply(t, planDeck, p.Edits)
	if !strings.Contains(out, "![bg w:50%](c.png)") {
		t.Fatalf("got %q", out)
	}
	r := Render(req(out, nil))
	if r.Images[2].Width != "50%" || !strings.Contains(r.HTML, "50%") {
		t.Fatalf("render %+v", r.Images[2])
	}
}

// A project file that does not load is a parse refusal with diagnostics, not a
// plan made against the wrong settings.
func TestPlanConfigErrorRefuses(t *testing.T) {
	src := "---\nslides: true\n---\n\n![](a.png)\n"
	r := req(src, map[string]string{path("slides.hcl"): "this is = = not hcl {{\n"})
	p := Plan(r, Gesture{Op: "resize", ID: "s0.b0.i0", Width: &Size{Value: 9}, Digest: Digest(r)})
	if p.Code != "parse" || len(p.Diagnostics) == 0 || len(p.Edits) != 0 {
		t.Fatalf("%+v", p)
	}
}

func TestPlanRefusals(t *testing.T) {
	templated := "---\nslides: true\ndata:\n  xs: [1, 2]\n---\n\n{{ range .xs }}\n![](a.png)\n\n{{ end }}\n\n![](b.png)\n"
	for _, c := range []struct {
		name string
		src  string
		g    Gesture
		code string
	}{
		{"unknown op", planDeck, Gesture{Op: "spin", ID: "s0.b1.i0"}, "bad-request"},
		{"unknown unit", planDeck, Gesture{Op: "resize", ID: "s0.b1.i0", Width: &Size{Value: 1, Unit: "em"}}, "bad-request"},
		{"no such image", planDeck, Gesture{Op: "resize", ID: "s9.b9.i9", Width: &Size{Value: 1}}, "no-target"},
		{"bad size", planDeck, Gesture{Op: "resize", ID: "s0.b1.i0", Width: &Size{Value: -3}}, "bad-size"},
		{"templated", templated, Gesture{Op: "resize", ID: "s0.b0.i0", Width: &Size{Value: 9}}, "locked"},
		{"reference image", "---\nslides: true\n---\n\n![a][r]\n\n[r]: x.png\n", Gesture{Op: "resize", ID: "s0.b0.i0", Width: &Size{Value: 9}}, "unsafe"},
		{"does not parse", "---\nslides: true\n---\n{{ nope }}", Gesture{Op: "resize", ID: "s0.b0.i0", Width: &Size{Value: 9}}, "parse"},
	} {
		p := planOf(c.src, c.g)
		if p.Code != c.code || p.Error == "" || len(p.Edits) != 0 || p.Edits == nil {
			t.Errorf("%s: %+v", c.name, p)
		}
	}
	// a parse failure carries the diagnostics
	if p := planOf("---\nslides: true\n---\n{{ nope }}", Gesture{Op: "resize", ID: "x"}); len(p.Diagnostics) == 0 {
		t.Error("no diagnostics for a deck that does not parse")
	}
}

// FuzzPlanReadsBack: whatever the text and the gesture, a plan that is not an
// error, once applied, is read by the preview as asked.
func FuzzPlanReadsBack(f *testing.F) {
	f.Add(planDeck, 0, 300.0)
	f.Add("---\nslides: true\n---\n![a *b* w:5](x.png) <!-- c -->\n", 0, 7.0)
	f.Add("---\nslides: true\n---\n![x `a](y.png) `](z.png)\n", 0, 5.0)
	f.Fuzz(func(t *testing.T, src string, n int, v float64) {
		r := Render(req(src, nil))
		if len(r.Images) == 0 {
			return
		}
		if n < 0 {
			n = -n
		}
		im := r.Images[n%len(r.Images)]
		p := planOf(src, Gesture{Op: "resize", ID: im.ID, Width: &Size{Value: v}})
		if p.Error != "" || len(p.Edits) == 0 {
			return
		}
		out, err := edit.Apply(src, p.Edits)
		if err != nil {
			t.Fatal(err)
		}
		r2 := Render(req(out, nil))
		if len(r2.Images) != len(r.Images) {
			t.Fatalf("images %d -> %d for %q", len(r.Images), len(r2.Images), out)
		}
		got := r2.Images[n%len(r.Images)]
		read := strconv.Itoa(int(math.Round(v))) + "px"
		if got.Width != read {
			t.Fatalf("asked %q, deck reads %q: %q", read, got.Width, out)
		}
	})
}
