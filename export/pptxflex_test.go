package export

import (
	"bytes"
	"context"
	"regexp"
	"strings"
	"testing"

	"github.com/go-slides/slides"
	"github.com/go-slides/slides/deck"
	"github.com/go-webengine/engine"
)

// The items of a flex row are shapes of their own in the editable deck: a
// pill's label and the arrow after it are on one baseline a few pixels apart,
// and were written into one text body, so the arrow showed inside the pill.
func TestPPTXFlexRowItemsAreSeparateShapes(t *testing.T) {
	src := "---\nstyle: |\n  .chain { display:flex; gap:10px; align-items:center }\n  .pill { border:2px solid #333; border-radius:30px; padding:5px 16px }\n  .chain .arrow { display:block; width:24px; text-align:center }\n---\n\n<div class=\"chain\"><div class=\"pill\">Poste</div><div class=\"arrow\">→</div><div class=\"pill\">Meso</div></div>\n"
	r, err := slides.Render([]byte(src), slides.Config{HTML: deck.HTMLAll}, deck.FrameBox)
	if err != nil {
		t.Fatal(err)
	}
	b := r.Doc()
	w := NewPPTX(b)
	if err := EachLayout(context.Background(), b, Options{}, func(_ int, l *engine.PageLayout) error { return w.AddLayout(l) }); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := w.Write(&buf); err != nil {
		t.Fatal(err)
	}
	s1 := string(zipFiles(t, buf.Bytes())["ppt/slides/slide1.xml"])
	text := regexp.MustCompile(`<a:t>([^<]*)</a:t>`)
	var boxes []string
	for _, sp := range strings.Split(s1, "</p:sp>") {
		var parts []string
		for _, m := range text.FindAllStringSubmatch(sp, -1) {
			parts = append(parts, m[1])
		}
		if len(parts) > 0 {
			boxes = append(boxes, strings.Join(parts, ""))
		}
	}
	want := []string{"Poste", "→", "Meso"}
	if len(boxes) != len(want) {
		t.Fatalf("text shapes %q, want %q", boxes, want)
	}
	for i := range want {
		if strings.TrimSpace(boxes[i]) != want[i] {
			t.Errorf("shape %d holds %q, want %q", i, boxes[i], want[i])
		}
	}
}
