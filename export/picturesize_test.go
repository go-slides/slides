package export

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"math/rand"
	"testing"

	"github.com/go-webengine/engine"
)

// photo is a photograph-like picture: smooth colour fields with sensor noise on
// them, which is what makes a PNG of a photograph tens of megabytes.
func photo(w, h int) *image.NRGBA {
	rng := rand.New(rand.NewSource(1))
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			noise := rng.Intn(25) - 12
			c := func(v int) uint8 { return uint8(max(0, min(255, v+noise))) }
			img.SetNRGBA(x, y, color.NRGBA{c(x * 255 / w), c(y * 255 / h), c((x + y) * 255 / (w + h)), 255})
		}
	}
	return img
}

// maxPhotoBytes is the bound a 3072x4096 photograph used as a slide background
// must stay under in the deck: at the slide's size and JPEG quality 85 it is a
// fraction of that; the native-size PNG it used to be was 38 MB.
const maxPhotoBytes = 1 << 20

func TestPictureAddDownsamplesAndEncodesOpaqueAsJPEG(t *testing.T) {
	var p pictures
	n, err := p.add(photo(3072, 4096), 1280, 720)
	if err != nil {
		t.Fatal(err)
	}
	if got := p.imageType(n - 1); got != "jpeg" {
		t.Errorf("type = %q, want jpeg", got)
	}
	data := p.data[n-1]
	if len(data) > maxPhotoBytes {
		t.Errorf("%d bytes, want at most %d", len(data), maxPhotoBytes)
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Width != 1280 || cfg.Height != 720 {
		t.Errorf("stored at %dx%d, want 1280x720", cfg.Width, cfg.Height)
	}
}

func TestPictureAddNeverUpsamples(t *testing.T) {
	var p pictures
	n, err := p.add(photo(64, 48), 1280, 720)
	if err != nil {
		t.Fatal(err)
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(p.data[n-1]))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Width != 64 || cfg.Height != 48 {
		t.Errorf("stored at %dx%d, want 64x48", cfg.Width, cfg.Height)
	}
}

func TestPictureAddKeepsTransparencyAndFlatColour(t *testing.T) {
	var p pictures
	clear := image.NewNRGBA(image.Rect(0, 0, 200, 100))
	for i := 0; i < len(clear.Pix); i += 4 {
		clear.Pix[i], clear.Pix[i+3] = 200, 128
	}
	n, err := p.add(clear, 100, 50)
	if err != nil {
		t.Fatal(err)
	}
	if got := p.imageType(n - 1); got != "png" {
		t.Errorf("a picture with transparency is %q, want png", got)
	}
	img, _, err := image.Decode(bytes.NewReader(p.data[n-1]))
	if err != nil {
		t.Fatal(err)
	}
	if r, _, _, a := img.At(10, 10).RGBA(); a>>8 != 128 || r == 0 {
		t.Errorf("the pixel is %v %v, want the colour kept at alpha 128", r, a)
	}
	flat := image.NewNRGBA(image.Rect(0, 0, 300, 300))
	for i := 0; i < len(flat.Pix); i += 4 {
		flat.Pix[i+1], flat.Pix[i+3] = 90, 255
	}
	n, err = p.add(flat, 300, 300)
	if err != nil {
		t.Fatal(err)
	}
	if got := p.imageType(n - 1); got != "png" {
		t.Errorf("flat colour is %q, want png (smaller than JPEG, and exact)", got)
	}
}

func TestPictureAddStoresOnceBySizeAndPixels(t *testing.T) {
	var p pictures
	a, _ := p.add(photo(400, 300), 200, 150)
	b, _ := p.add(photo(400, 300), 200, 150)
	c, _ := p.add(photo(400, 300), 100, 75)
	if a != b {
		t.Errorf("the same picture at the same size is stored twice (%d, %d)", a, b)
	}
	if c == a {
		t.Errorf("the same picture at another size shares picture %d", a)
	}
}

// A 3072x4096 photograph as a slide background: the deck holds it at the slide's
// size, as a JPEG, in the PPTX and in the ODP.
func TestHugeBackgroundStaysSmall(t *testing.T) {
	var jb bytes.Buffer
	if err := jpeg.Encode(&jb, photo(3072, 4096), &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	b := build(t, "---\ntheme: default\n---\n![bg](data:image/jpeg;base64,"+base64.StdEncoding.EncodeToString(jb.Bytes())+")\n\n# Title\n")
	for _, w := range []struct {
		name string
		w    interface {
			AddLayout(*engine.PageLayout) error
			Write(io.Writer) error
		}
	}{{"pptx", NewPPTX(b)}, {"odp", NewODP(b)}} {
		t.Run(w.name, func(t *testing.T) {
			if err := EachLayout(context.Background(), b, Options{NoFonts: true}, func(_ int, l *engine.PageLayout) error { return w.w.AddLayout(l) }); err != nil {
				t.Fatal(err)
			}
			var buf bytes.Buffer
			if err := w.w.Write(&buf); err != nil {
				t.Fatal(err)
			}
			if buf.Len() > maxPhotoBytes {
				t.Errorf("the deck is %d bytes, want at most %d", buf.Len(), maxPhotoBytes)
			}
		})
	}
}
