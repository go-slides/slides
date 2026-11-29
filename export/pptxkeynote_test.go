package export

import (
	"bytes"
	"context"
	"encoding/binary"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/go-slides/slides"
	"github.com/go-slides/slides/deck"
	"github.com/go-webengine/engine"
)

// A border-only pill is one path with two outlines. Keynote fills a path
// non-zero, so the inner outline must run the other way round or the pill is
// solid (measured in Keynote with the audition deck: every pill filled).
func TestPPTXBorderRingWindsOppositely(t *testing.T) {
	src := "---\nstyle: |\n  .pill { border:2px solid #333; border-radius:30px; padding:5px 16px; display:inline-block }\n---\n\n<div class=\"pill\">Ring</div>\n"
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
	pt := regexp.MustCompile(`<a:pt x="(-?\d+)" y="(-?\d+)"/>`)
	rings := 0
	for _, path := range regexp.MustCompile(`<a:path [^>]*>(.*?)</a:path>`).FindAllStringSubmatch(s1, -1) {
		subs := strings.Split(path[1], "<a:moveTo>")[1:]
		if len(subs) != 2 {
			continue
		}
		rings++
		var dir [2]float64
		for i, s := range subs {
			var pts [][2]float64
			for _, m := range pt.FindAllStringSubmatch(s, -1) {
				x, _ := strconv.ParseFloat(m[1], 64)
				y, _ := strconv.ParseFloat(m[2], 64)
				pts = append(pts, [2]float64{x, y})
			}
			for j := range pts {
				a, c := pts[j], pts[(j+1)%len(pts)]
				dir[i] += a[0]*c[1] - c[0]*a[1]
			}
		}
		if dir[0]*dir[1] >= 0 {
			t.Errorf("outer and inner outline wind alike (%v): Keynote fills the ring solid", dir)
		}
	}
	if rings == 0 {
		t.Fatal("no two-outline path in the slide: the border is no longer a ring")
	}
}

// PowerPoint's embedded fonts are .fntdata parts of Embedded OpenType, which
// is what LibreOffice reads; bare TrueType parts were ignored by it.
func TestPPTXFontsAreEmbeddedOpenType(t *testing.T) {
	b := build(t, editableDeck(t))
	w := NewPPTX(b)
	if err := EachLayout(context.Background(), b, Options{}, func(_ int, l *engine.PageLayout) error { return w.AddLayout(l) }); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := w.Write(&buf); err != nil {
		t.Fatal(err)
	}
	files := zipFiles(t, buf.Bytes())
	n := 0
	for name, data := range files {
		if !strings.HasPrefix(name, "ppt/fonts/") {
			continue
		}
		n++
		if !strings.HasSuffix(name, ".fntdata") {
			t.Errorf("%s: not a .fntdata part", name)
		}
		if len(data) < 36 || binary.LittleEndian.Uint16(data[34:]) != 0x504C {
			t.Errorf("%s: no EOT header", name)
		}
	}
	if n == 0 {
		t.Fatal("no embedded font")
	}
	if !strings.Contains(string(files["[Content_Types].xml"]), "application/x-fontdata") {
		t.Error("font parts are not typed application/x-fontdata")
	}
}
