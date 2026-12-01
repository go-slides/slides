package editor

import (
	"encoding/json"
	"math"
	"strconv"
	"strings"
	"testing"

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
	if string(b) != `{"id":"s0.b1.i0","element":"s0.b1","alt":[`+itoa(r.Images[0].Alt[0])+`,`+itoa(r.Images[0].Alt[1])+`],"width":"100px"}` {
		t.Fatalf("image json %s", b)
	}
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

func TestPlanResizeEndToEnd(t *testing.T) {
	p := Plan(req(planDeck, nil), Gesture{Op: "resize", ID: "s0.b1.i0", Width: &Size{Value: 320}, Height: &Size{Value: 200, Unit: "px"}})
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
	if again := Plan(req(out, nil), Gesture{Op: "resize", ID: "s0.b1.i0", Width: &Size{Value: 320}}); again.Error != "" || len(again.Edits) != 0 {
		t.Fatalf("no-op: %+v", again)
	}
}

func TestPlanPercent(t *testing.T) {
	// an inline image ignores a percentage: refused, not written and ignored
	p := Plan(req(planDeck, nil), Gesture{Op: "resize", ID: "s0.b1.i0", Width: &Size{Value: 50, Unit: "%"}})
	if p.Code != "unsupported" || len(p.Edits) != 0 {
		t.Fatalf("inline: %+v", p)
	}
	// a background image takes it, and the preview shows it
	p = Plan(req(planDeck, nil), Gesture{Op: "resize", ID: "s1.b1.i1", Width: &Size{Value: 50, Unit: "%"}})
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
	p := Plan(r, Gesture{Op: "resize", ID: "s0.b0.i0", Width: &Size{Value: 9}})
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
		p := Plan(req(c.src, nil), c.g)
		if p.Code != c.code || p.Error == "" || len(p.Edits) != 0 || p.Edits == nil {
			t.Errorf("%s: %+v", c.name, p)
		}
	}
	// a parse failure carries the diagnostics
	if p := Plan(req("---\nslides: true\n---\n{{ nope }}", nil), Gesture{Op: "resize", ID: "x"}); len(p.Diagnostics) == 0 {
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
		p := Plan(req(src, nil), Gesture{Op: "resize", ID: im.ID, Width: &Size{Value: v}})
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
