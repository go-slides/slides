package export

import (
	"bytes"
	"crypto/sha256"
	"image"
	"image/draw"
	"image/jpeg"
	"image/png"
	"math"
	"strings"

	"github.com/go-odf/odf"
	"github.com/go-ooxml/ooxml"
	"github.com/go-opentype/opentype"
	"github.com/go-webengine/engine"
	"github.com/go-webengine/engine/css"
	"github.com/go-webengine/engine/officecanvas"
	"github.com/go-webengine/engine/paint"
)

// record draws a slide's layout into an office canvas: the slide as the
// filled shapes, gradients, lines of text and pictures an editable deck is
// made of, at the layout's own positions.
func record(l *engine.PageLayout, faces map[*opentype.Font]*officecanvas.Face) (officecanvas.Page, image.Rectangle) {
	page := l.Page()
	var links []officecanvas.Link
	for _, ln := range l.Links() {
		links = append(links, officecanvas.Link{Rect: ln.Rect, Href: ln.Href})
	}
	c := officecanvas.New(page, links, faces)
	l.PaintVector(c)
	return c.Page(), page
}

// pictures stores each distinct picture once: the same pixels — a
// background shown on every slide, decoded again for each — are one image
// in the deck.
type pictures struct {
	index map[[32]byte]int
	data  [][]byte
	types []string // "png" or "gif", by picture
	// svg are the deck's animated SVG images, and sink what the slide being
	// recorded needs of them (svgemit.go); nested is the depth of groups being
	// converted, within which a drawing is not looked for.
	svg    *SVGAnimations
	sink   *svgSink
	nested int
}

// imageType is the type of the n-th picture (1-based).
func (p *pictures) imageType(i int) string {
	if i < len(p.types) && p.types[i] != "" {
		return p.types[i]
	}
	return "png"
}

// gifPicture is the first frame of an animated GIF, which a shape shows as the
// GIF: add stores the GIF itself.
type gifPicture struct {
	image.Image
	data []byte
}

// addRaw stores a picture as it is, of the type given ("gif").
func (p *pictures) addRaw(data []byte, typ string) int {
	if p.index == nil {
		p.index = map[[32]byte]int{}
	}
	key := sha256.Sum256(append([]byte(typ+":"), data...))
	if i, ok := p.index[key]; ok {
		return i
	}
	return p.store(key, data, typ)
}

// store keeps one encoded picture under key, of the given type, and returns
// its 1-based number.
func (p *pictures) store(key [32]byte, data []byte, typ string) int {
	p.data = append(p.data, data)
	for len(p.types) < len(p.data)-1 {
		p.types = append(p.types, "png")
	}
	p.types = append(p.types, typ)
	p.index[key] = len(p.data)
	return len(p.data)
}

// jpegQuality is the quality (1-100, image/jpeg.Options) an opaque picture is
// encoded at: 85 is visually lossless for photographs and screenshots at a
// fraction of the size of PNG.
const jpegQuality = 85

// add returns the picture's 1-based number. A picture drawn at w x h device
// pixels (the whole picture, before any crop) is stored at no more than that:
// the pixels a slide can show, never more than the picture has. An opaque
// picture is stored as JPEG, or as PNG where that is smaller (flat colours,
// line art); one with transparency as PNG at the default compression. It is
// encoded the first time its pixels and size are seen. A w or h of 0 leaves
// the picture at its own size.
func (p *pictures) add(img image.Image, w, h float64) (int, error) {
	if g, ok := img.(*gifPicture); ok {
		return p.addRaw(g.data, "gif"), nil
	}
	if p.index == nil {
		p.index = map[[32]byte]int{}
	}
	n := toNRGBA(img)
	b := n.Bounds()
	tw, th := targetSize(b, w, h)
	hs := sha256.New()
	var dim [16]byte
	for i, v := range [4]int{b.Dx(), b.Dy(), tw, th} {
		dim[4*i], dim[4*i+1], dim[4*i+2], dim[4*i+3] = byte(v>>24), byte(v>>16), byte(v>>8), byte(v)
	}
	hs.Write(dim[:])
	for y := b.Min.Y; y < b.Max.Y; y++ {
		hs.Write(n.Pix[n.PixOffset(b.Min.X, y):n.PixOffset(b.Max.X, y)])
	}
	var key [32]byte
	copy(key[:], hs.Sum(nil))
	if i, ok := p.index[key]; ok {
		return i, nil
	}
	n = downsample(n, tw, th)
	data, typ, err := encodePicture(n)
	if err != nil {
		return 0, err
	}
	return p.store(key, data, typ), nil
}

// drawnSize is the extent of a whole picture of which a fraction frac is shown
// across extent: 0 (no limit) when nothing of it is.
func drawnSize(extent, frac float64) float64 {
	if frac <= 0 {
		return 0
	}
	return extent / frac
}

// targetSize is the size a picture of bounds b is stored at for a drawn size
// of w x h: that size rounded up, but never larger than the picture itself.
func targetSize(b image.Rectangle, w, h float64) (int, int) {
	tw, th := b.Dx(), b.Dy()
	if w >= 1 && w < float64(tw) {
		tw = int(math.Ceil(w))
	}
	if h >= 1 && h < float64(th) {
		th = int(math.Ceil(h))
	}
	return tw, th
}

// encodePicture encodes an opaque picture as JPEG (or PNG when that is
// smaller) and any other as PNG at the default compression.
func encodePicture(n *image.NRGBA) ([]byte, string, error) {
	var pb bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.DefaultCompression}).Encode(&pb, n); err != nil {
		return nil, "", err
	}
	if !opaque(n) {
		return pb.Bytes(), "png", nil
	}
	var jb bytes.Buffer
	if err := jpeg.Encode(&jb, n, &jpeg.Options{Quality: jpegQuality}); err != nil {
		return nil, "", err
	}
	if jb.Len() < pb.Len() {
		return jb.Bytes(), "jpeg", nil
	}
	return pb.Bytes(), "png", nil
}

func opaque(n *image.NRGBA) bool {
	b := n.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		row := n.Pix[n.PixOffset(b.Min.X, y):n.PixOffset(b.Max.X, y)]
		for i := 3; i < len(row); i += 4 {
			if row[i] != 0xff {
				return false
			}
		}
	}
	return true
}

// downsample shrinks n to w x h by averaging the source pixels each new pixel
// covers (a box filter, with the colours weighted by alpha). It never enlarges.
func downsample(n *image.NRGBA, w, h int) *image.NRGBA {
	b := n.Bounds()
	if w >= b.Dx() && h >= b.Dy() {
		return n
	}
	w, h = min(w, b.Dx()), min(h, b.Dy())
	out := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		y0, y1 := y*b.Dy()/h, max((y+1)*b.Dy()/h, y*b.Dy()/h+1)
		for x := 0; x < w; x++ {
			x0, x1 := x*b.Dx()/w, max((x+1)*b.Dx()/w, x*b.Dx()/w+1)
			var r, g, bl, a, cnt uint64
			for sy := y0; sy < y1; sy++ {
				o := n.PixOffset(b.Min.X+x0, b.Min.Y+sy)
				for sx := x0; sx < x1; sx++ {
					pa := uint64(n.Pix[o+3])
					r += uint64(n.Pix[o]) * pa
					g += uint64(n.Pix[o+1]) * pa
					bl += uint64(n.Pix[o+2]) * pa
					a += pa
					cnt++
					o += 4
				}
			}
			d := out.PixOffset(x, y)
			if a > 0 {
				out.Pix[d], out.Pix[d+1], out.Pix[d+2] = uint8((r+a/2)/a), uint8((g+a/2)/a), uint8((bl+a/2)/a)
			}
			out.Pix[d+3] = uint8((a + cnt/2) / cnt)
		}
	}
	return out
}

func toNRGBA(img image.Image) *image.NRGBA {
	if n, ok := img.(*image.NRGBA); ok {
		return n
	}
	b := img.Bounds()
	n := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(n, n.Bounds(), img, b.Min, draw.Src)
	return n
}

// crop cuts the given fractions off a picture's sides.
func crop(img image.Image, c [4]float64) image.Image {
	if c == [4]float64{} {
		return img
	}
	n := toNRGBA(img)
	b := n.Bounds()
	r := image.Rect(
		b.Min.X+int(math.Round(c[0]*float64(b.Dx()))), b.Min.Y+int(math.Round(c[1]*float64(b.Dy()))),
		b.Max.X-int(math.Round(c[2]*float64(b.Dx()))), b.Max.Y-int(math.Round(c[3]*float64(b.Dy()))),
	)
	if r.Empty() {
		return n
	}
	return n.SubImage(r)
}

// embeddedFaces groups the faces the deck's text is set in by family, with
// their font files, leaving out the fonts whose licence forbids it.
type familyFaces struct {
	family string
	faces  [4][]byte // regular, bold, italic, bold italic
}

func embeddedFaces(faces map[*opentype.Font]*officecanvas.Face) []familyFaces {
	byFamily := map[string]*familyFaces{}
	var order []string
	for _, f := range faces {
		if !f.Embeddable {
			continue
		}
		ff := byFamily[f.Family]
		if ff == nil {
			ff = &familyFaces{family: f.Family}
			byFamily[f.Family] = ff
			order = append(order, f.Family)
		}
		slot := 0
		if f.Bold {
			slot |= 1
		}
		if f.Italic {
			slot |= 2
		}
		if ff.faces[slot] == nil {
			ff.faces[slot] = officecanvas.SFNT(f.Font)
		}
	}
	sortStrings(order)
	out := make([]familyFaces, 0, len(order))
	for _, f := range order {
		out = append(out, *byFamily[f])
	}
	return out
}

func sortStrings(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j-1] > s[j]; j-- {
			s[j-1], s[j] = s[j], s[j-1]
		}
	}
}

func rgba(c css.Color) ooxml.RGBA { return ooxml.RGBA{R: c.R, G: c.G, B: c.B, A: c.A} }

// pptxShapes turns a recorded slide into DrawingML shapes, k EMU per device
// pixel and pt points per device pixel.
func pptxShapes(pg officecanvas.Page, k, pt float64, pics *pictures) (*ooxml.Fill, []ooxml.Shape, []int, error) {
	var bg *ooxml.Fill
	if pg.Background != nil {
		bg = &ooxml.Fill{Kind: ooxml.FillSolid, Color: rgba(*pg.Background)}
	}
	out, from, err := pptxShapeList(pg.Shapes, k, pt, pics)
	return bg, out, from, err
}

// pptxShapeList converts shapes in order, a group (an SVG drawn as vector
// shapes) into a p:grpSp of its members. from[j] is the index in shapes of
// the shape out[j] was made from: some are left out.
func pptxShapeList(shapes []officecanvas.Shape, k, pt float64, pics *pictures) (out []ooxml.Shape, from []int, err error) {
	emu := func(v float64) int64 { return int64(math.Round(v * k)) }
	shapes, origin, fxs := pics.expandSVG(shapes)
	for si, s := range shapes {
		sh := ooxml.Shape{X: emu(s.Bounds.X), Y: emu(s.Bounds.Y), W: max(emu(s.Bounds.W), 1), H: max(emu(s.Bounds.H), 1)}
		switch s.Kind {
		case officecanvas.KindGroup:
			pics.nested++
			members, _, err := pptxShapeList(s.Group, k, pt, pics)
			pics.nested--
			if err != nil {
				return nil, nil, err
			}
			if len(members) == 0 {
				continue
			}
			sh.Group = members
		case officecanvas.KindImage:
			// The box shows the picture less its crop: the whole picture is
			// that much larger.
			fw, fh := 1-s.Crop[0]-s.Crop[2], 1-s.Crop[1]-s.Crop[3]
			n, err := pics.add(s.Image, drawnSize(s.Bounds.W, fw), drawnSize(s.Bounds.H, fh))
			if err != nil {
				return nil, nil, err
			}
			sh.Image, sh.Crop = n, s.Crop
		case officecanvas.KindText:
			for _, r := range s.Runs {
				sh.Text = append(sh.Text, ooxml.TextRun{
					Text: r.Text, Font: r.Face.Family, Size: math.Max(math.Round(r.Size*pt*100)/100, 1),
					Bold: r.Face.Bold, Italic: r.Face.Italic, Color: rgba(r.Color), Link: r.Link, Spacing: r.Spacing * pt,
				})
			}
		case officecanvas.KindGradient, officecanvas.KindFill:
			if s.Kind == officecanvas.KindGradient && s.Gradient.Radial {
				// A DrawingML radial gradient is a circle grown to the box,
				// a CSS one an ellipse to a corner: drawn as a picture of
				// itself, it is the one the slide shows.
				img := s.Render(k / emuPerPixel) // a pixel per CSS pixel: a gradient is smooth
				if img == nil {
					continue
				}
				n, err := pics.add(img, 0, 0)
				if err != nil {
					return nil, nil, err
				}
				sh.Image = n
				break
			}
			if !s.Rect {
				sh.Geometry.Paths = pathsEMU(s.Path, s.Bounds, k)
			}
			if s.Kind == officecanvas.KindFill {
				sh.Fill = ooxml.Fill{Kind: ooxml.FillSolid, Color: rgba(s.Color)}
			} else {
				g := s.Gradient
				f := ooxml.Fill{Kind: ooxml.FillGradient, Angle: g.Angle, Radial: g.Radial, Center: g.Center}
				for _, st := range g.Stops {
					f.Stops = append(f.Stops, ooxml.GradientStop{Pos: st.Pos, Color: rgba(st.Color)})
				}
				if len(f.Stops) < 2 {
					continue
				}
				sh.Fill = f
			}
		}
		out = append(out, sh)
		from = append(from, originOf(origin, si))
		if fx := fxs[si]; fx != nil {
			fx.index = len(out) - 1
			pics.sink.effects = append(pics.sink.effects, *fx)
		}
	}
	return out, from, nil
}

func pathsEMU(p *paint.Path, b paint.Rect, k float64) [][]ooxml.PathCmd {
	pt := func(q paint.Point) ooxml.Point {
		return ooxml.Point{X: int64(math.Round((q.X - b.X) * k)), Y: int64(math.Round((q.Y - b.Y) * k))}
	}
	var out [][]ooxml.PathCmd
	var cur []ooxml.PathCmd
	for _, op := range p.Ops {
		switch op.Kind {
		case paint.PathMoveTo:
			if len(cur) > 0 {
				out = append(out, cur)
			}
			cur = []ooxml.PathCmd{{Op: 'M', P: [3]ooxml.Point{pt(op.P[0])}}}
		case paint.PathLineTo:
			cur = append(cur, ooxml.PathCmd{Op: 'L', P: [3]ooxml.Point{pt(op.P[0])}})
		case paint.PathCubeTo:
			cur = append(cur, ooxml.PathCmd{Op: 'C', P: [3]ooxml.Point{pt(op.P[0]), pt(op.P[1]), pt(op.P[2])}})
		case paint.PathClose:
			cur = append(cur, ooxml.PathCmd{Op: 'Z'})
		}
	}
	if len(cur) > 0 {
		out = append(out, cur)
	}
	return out
}

func odfRGBA(c css.Color) odf.RGBA { return odf.RGBA{R: c.R, G: c.G, B: c.B, A: c.A} }

// odpShapes turns a recorded slide into ODF draw shapes, px CSS pixels and pt
// points per device pixel. A gradient, which an ODF gradient could only say
// with two colours, is drawn as a picture of itself.
func odpShapes(pg officecanvas.Page, px, pt float64, pics *pictures) (*odf.RGBA, []odf.Shape, []int, error) {
	var bg *odf.RGBA
	if pg.Background != nil {
		c := odfRGBA(*pg.Background)
		bg = &c
	}
	out, from, err := odpShapeList(pg.Shapes, px, pt, pics)
	return bg, out, from, err
}

// odpShapeList converts shapes in order, a group (an SVG drawn as vector
// shapes) into a draw:g of its members.
func odpShapeList(shapes []officecanvas.Shape, px, pt float64, pics *pictures) (out []odf.Shape, from []int, err error) {
	shapes, origin, fxs := pics.expandSVG(shapes)
	for si, s := range shapes {
		sh := odf.Shape{X: s.Bounds.X * px, Y: s.Bounds.Y * px, W: s.Bounds.W * px, H: s.Bounds.H * px}
		switch s.Kind {
		case officecanvas.KindGroup:
			pics.nested++
			members, _, err := odpShapeList(s.Group, px, pt, pics)
			pics.nested--
			if err != nil {
				return nil, nil, err
			}
			if len(members) == 0 {
				continue
			}
			sh.Group = members
		case officecanvas.KindImage:
			n, err := pics.add(crop(s.Image, s.Crop), s.Bounds.W, s.Bounds.H)
			if err != nil {
				return nil, nil, err
			}
			sh.Kind, sh.Image = odf.ShapeImage, n
		case officecanvas.KindGradient:
			img := s.Render(px) // a pixel per CSS pixel: a gradient is smooth
			if img == nil {
				continue
			}
			n, err := pics.add(img, 0, 0)
			if err != nil {
				return nil, nil, err
			}
			sh.Kind, sh.Image = odf.ShapeImage, n
		case officecanvas.KindText:
			sh.Kind = odf.ShapeText
			for _, r := range s.Runs {
				sh.Text = append(sh.Text, odf.TextRun{
					Text: r.Text, Font: r.Face.Family, Size: math.Max(math.Round(r.Size*pt*100)/100, 1),
					Bold: r.Face.Bold, Italic: r.Face.Italic, Color: odfRGBA(r.Color), Link: r.Link, Spacing: r.Spacing * pt,
				})
			}
		case officecanvas.KindFill:
			sh.Fill = odfRGBA(s.Color)
			if !s.Rect {
				sh.Kind, sh.NonZero = odf.ShapePath, !s.EvenOdd
				// In hundredths of a pixel, then back: pathsEMU rounds.
				for _, path := range pathsEMU(s.Path, s.Bounds, px*100) {
					var cmds []odf.PathCmd
					for _, c := range path {
						cmds = append(cmds, odf.PathCmd{Op: c.Op, P: [3][2]float64{
							{float64(c.P[0].X) / 100, float64(c.P[0].Y) / 100}, {float64(c.P[1].X) / 100, float64(c.P[1].Y) / 100}, {float64(c.P[2].X) / 100, float64(c.P[2].Y) / 100}}})
					}
					sh.Paths = append(sh.Paths, cmds)
				}
			}
		}
		out = append(out, sh)
		from = append(from, originOf(origin, si))
		if fx := fxs[si]; fx != nil {
			fx.index = len(out) - 1
			pics.sink.effects = append(pics.sink.effects, *fx)
		}
	}
	return out, from, nil
}

// slideName is a slide's name: its first heading, else empty (the writers
// number it).
func joinNotes(notes []string) string { return strings.Join(notes, "\n\n") }
