package export

import (
	"image"
	"image/color"
	"strings"
	"testing"
)

func TestDrawnSize(t *testing.T) {
	for _, c := range []struct{ extent, frac, want float64 }{
		{10, 0, 0}, {10, -1, 0}, {10, 0.5, 20}, {10, 1, 10},
	} {
		if got := drawnSize(c.extent, c.frac); got != c.want {
			t.Errorf("drawnSize(%v, %v) = %v, want %v", c.extent, c.frac, got, c.want)
		}
	}
}

func TestDownsampleBounds(t *testing.T) {
	n := image.NewNRGBA(image.Rect(0, 0, 10, 10))
	for _, c := range []struct {
		w, h         int
		same         bool
		wantW, wantH int
	}{
		{10, 10, true, 10, 10},
		{20, 20, true, 10, 10},
		{5, 10, false, 5, 10},
		{10, 5, false, 10, 5},
		{5, 5, false, 5, 5},
	} {
		got := downsample(n, c.w, c.h)
		if (got == n) != c.same {
			t.Errorf("downsample(%d, %d): same picture = %v, want %v", c.w, c.h, got == n, c.same)
		}
		if b := got.Bounds(); b.Dx() != c.wantW || b.Dy() != c.wantH {
			t.Errorf("downsample(%d, %d) = %v, want %dx%d", c.w, c.h, b, c.wantW, c.wantH)
		}
	}
}

// noisy is a picture PNG compresses badly and JPEG well: smooth in blocks,
// with a little pseudo-random jitter.
func noisy(w, h int, alpha uint8) *image.NRGBA {
	n := image.NewNRGBA(image.Rect(0, 0, w, h))
	s := uint32(1)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			s = s*1664525 + 1013904223
			j := uint8(s >> 28)
			n.SetNRGBA(x, y, color.NRGBA{R: uint8(x) + j, G: uint8(y) + j, B: uint8(x+y) + j, A: alpha})
		}
	}
	return n
}

func TestEncodePictureChoice(t *testing.T) {
	if _, typ, err := encodePicture(noisy(64, 64, 255)); err != nil || typ != "jpeg" {
		t.Errorf("opaque noisy picture: %q, %v; want jpeg", typ, err)
	}
	// Transparent pixels keep their alpha, so the picture is PNG even where
	// JPEG would be smaller.
	if _, typ, err := encodePicture(noisy(64, 64, 200)); err != nil || typ != "png" {
		t.Errorf("transparent noisy picture: %q, %v; want png", typ, err)
	}
}

func TestEncodePictureErrors(t *testing.T) {
	// An empty picture cannot be PNG-encoded: the error is PNG's.
	_, _, err := encodePicture(image.NewNRGBA(image.Rect(0, 0, 0, 0)))
	if err == nil || !strings.Contains(err.Error(), "png") {
		t.Errorf("empty picture: err = %v, want a png error", err)
	}
	// Wider than JPEG allows (65535): PNG takes it, JPEG does not.
	wide := image.NewNRGBA(image.Rect(0, 0, 1<<16, 1))
	for x := 0; x < 1<<16; x++ {
		wide.SetNRGBA(x, 0, color.NRGBA{A: 255})
	}
	if _, _, err := encodePicture(wide); err == nil {
		t.Error("picture too wide for JPEG: no error")
	}
}

func TestPicturesAddEncodeError(t *testing.T) {
	var p pictures
	if _, err := p.add(image.NewNRGBA(image.Rect(0, 0, 0, 0)), 0, 0); err == nil {
		t.Error("add of an empty picture: no error")
	}
}
