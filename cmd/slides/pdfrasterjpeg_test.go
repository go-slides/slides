package main

import (
	"bytes"
	"image"
	"image/color"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-slides/slides/export"
)

// --pdf-raster-format jpeg embeds each page as DCTDecode bytes, smaller than
// the lossless page for a photograph, and --jpeg-quality moves the size; the
// default stays lossless (FlateDecode).
func TestPDFRasterJPEG(t *testing.T) {
	dir := t.TempDir()
	deck := filepath.Join(dir, "deck.md")
	// a photograph-like picture (smooth shapes and a grain) on each slide:
	// what a deflate cannot shrink and a JPEG can
	photo := image.NewRGBA(image.Rect(0, 0, 640, 360))
	rng := rand.New(rand.NewPCG(1, 2))
	for y := 0; y < 360; y++ {
		for x := 0; x < 640; x++ {
			g := uint8(rng.IntN(24))
			photo.Set(x, y, color.RGBA{uint8(x*255/640) + g, uint8(y*255/360) + g, uint8((x+y)/4) + g, 255})
		}
	}
	var png bytes.Buffer
	if err := export.PNG(&png, photo); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "photo.png"), png.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	src := "![bg](photo.png)\n\n# One\n\n---\n\n![bg](photo.png)\n\n# Two\n"
	if err := os.WriteFile(deck, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	build := func(args ...string) string {
		t.Helper()
		out, stderr, err := run(t, append([]string{"build", deck, "-o", "-", "--pdf-raster", "--allow-local-files"}, args...)...)
		if err != nil || !strings.HasPrefix(out, "%PDF-") {
			t.Fatalf("%v: %v %s", args, err, stderr)
		}
		return out
	}
	lossless := build()
	if strings.Contains(lossless, "/DCTDecode") || !strings.Contains(lossless, "/FlateDecode") {
		t.Error("the default raster PDF is not lossless")
	}
	if explicit := build("--pdf-raster-format", "png"); explicit != lossless {
		t.Error("--pdf-raster-format png differs from the default")
	}
	hi := build("--pdf-raster-format", "jpeg", "--jpeg-quality", "95")
	lo := build("--pdf-raster-format", "jpeg", "--jpeg-quality", "30")
	if n := strings.Count(hi, "/DCTDecode"); n != 2 {
		t.Errorf("%d DCTDecode images for two pages", n)
	}
	if !(len(lo) < len(hi) && len(lo) < len(lossless)/2) {
		t.Errorf("sizes: lossless %d, q95 %d, q30 %d", len(lossless), len(hi), len(lo))
	}
	for _, args := range [][]string{
		{"build", deck, "-o", "-", "--pdf", "--pdf-raster-format", "jpeg"},
		{"build", deck, "-o", "-", "--pdf-raster", "--pdf-raster-format", "gif"},
	} {
		if _, _, err := run(t, args...); err == nil {
			t.Errorf("%v accepted", args)
		}
	}
}
