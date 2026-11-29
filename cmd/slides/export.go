package main

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/go-webengine/engine"

	"github.com/go-slides/slides"
	"github.com/go-slides/slides/deck"
	"github.com/go-slides/slides/export"
)

// env is what a conversion needs of the command that runs it: a context and
// the two streams. Conversions run in parallel, so each gets streams of its
// own (see runJobs).
type env struct {
	ctx            context.Context
	stdout, stderr io.Writer
}

// warn prints the warnings of a build.
func (e env) warn(ws []string) {
	for _, w := range ws {
		fmt.Fprintln(e.stderr, "slides: warning:", w)
	}
}

// format is what build writes: "html", "pdf", "images:png", "images:jpeg",
// "image:png" or "image:jpeg". The flags say it; without them, the output
// file's extension does, as in marp-cli.
func (o *options) format() (string, error) {
	var chosen []string
	if o.pdf || o.pdfRaster {
		chosen = append(chosen, "pdf")
	}
	if o.pptx || o.pptxRaster {
		chosen = append(chosen, "pptx")
	}
	if o.odp || o.odpRaster {
		chosen = append(chosen, "odp")
	}
	if o.notes {
		chosen = append(chosen, "notes")
	}
	for name, v := range map[string]string{"images": o.images, "image": o.image} {
		if v == "" {
			continue
		}
		f, err := imageFormat(v)
		if err != nil {
			return "", fmt.Errorf("--%s: %w", name, err)
		}
		chosen = append(chosen, name+":"+f)
	}
	switch len(chosen) {
	case 0:
	case 1:
		return chosen[0], nil
	default:
		return "", fmt.Errorf("--pdf, --pptx, --odp, --notes, --images and --image are exclusive")
	}
	// With --input-dir the output is a directory, whose extension, if it has
	// one, says nothing about the format.
	if !o.mirrored {
		switch strings.ToLower(filepath.Ext(o.output)) {
		case ".html", ".htm":
			return "html", nil
		case ".txt":
			return "notes", nil
		case ".pdf":
			return "pdf", nil
		case ".pptx":
			return "pptx", nil
		case ".odp":
			return "odp", nil
		case ".png":
			return "image:png", nil
		case ".jpg", ".jpeg":
			return "image:jpeg", nil
		}
	}
	if o.pdfOptionsAsked {
		// As marp-cli: --pdf-notes or --pdf-outlines asks for a PDF when
		// nothing else says what to write.
		return "pdf", nil
	}
	return "html", nil
}

// pdfOptions is what the PDF carries. The outline is on unless --pdf-outlines
// is turned off, which marp-cli's default is not: it writes none unless asked.
// go-slides has always written one, and an outline costs a few hundred bytes
// and makes a deck navigable, so the default stays and --pdf-outlines=false
// (or marp-cli's --no-pdf-outlines) turns it off. --pdf-outlines.pages and
// .headings choose the entries, as in marp-cli.
func (o *options) pdfOptions() export.PDFOptions {
	on := o.pdfOutlines && !o.noPDFOutlines
	return export.PDFOptions{
		Notes:           o.pdfNotes,
		OutlinePages:    on && o.outlinePages && !o.noOutlinePages,
		OutlineHeadings: on && o.outlineHeadings && !o.noOutlineHeadings,
		// a raster page is one picture: nothing to tag
		Untagged: !o.pdfTags || o.noPDFTags || o.pdfRaster,
		Lang:     o.lang,
	}
}

// rasterFormat names how --pdf-raster stores a page: "png" (deflated pixels,
// lossless, the default) or "jpeg" (DCTDecode, lossy, --jpeg-quality).
func rasterFormat(v string) (string, error) {
	switch strings.ToLower(v) {
	case "png", "lossless":
		return "png", nil
	case "jpeg", "jpg":
		return "jpeg", nil
	}
	return "", fmt.Errorf("%q is not png or jpeg", v)
}

func imageFormat(v string) (string, error) {
	switch strings.ToLower(v) {
	case "png":
		return "png", nil
	case "jpeg", "jpg":
		return "jpeg", nil
	}
	return "", fmt.Errorf("%q is not png or jpeg", v)
}

// exportOptions are the rendering options for the deck at path.
func (o *options) exportOptions(path, format string) (export.Options, error) {
	dir, err := filepath.Abs(filepath.Dir(path))
	if err != nil {
		return export.Options{}, err
	}
	if o.imageScale <= 0 || o.imageScale > 8 {
		return export.Options{}, fmt.Errorf("--image-scale %v: want a value in (0, 8]", o.imageScale)
	}
	scale := o.imageScale
	if (format == "pptx" || format == "odp") && !o.imageScaleSet {
		// A deck is shown full screen: marp-cli renders PPTX at 2 by
		// default, and an OpenDocument deck is shown the same way.
		scale = 2
	}
	opts := export.Options{
		BaseURL:     "file://" + filepath.ToSlash(dir) + "/",
		JPEGQuality: o.jpegQuality,
		Scale:       scale,
	}
	if o.allowLocalFiles {
		// Only the deck's own directory, as marp-cli's --allow-local-files
		// is meant to be used: a deck from elsewhere cannot read ~/.ssh.
		opts.FileRoot = dir
	}
	return opts, nil
}

// exportBytes renders the deck as one document: "pdf", "pptx", "odp" or
// "image:png" / "image:jpeg", the first slide. It is what the server answers
// with, and what a build writes.
func exportBytes(e env, o *options, b *slides.Build, opts export.Options, path, format string) ([]byte, error) {
	ctx := e.ctx
	kind, imgFormat, _ := strings.Cut(format, ":")
	// The images the deck names are read once: the local files the options do
	// not allow are said, and an animated SVG is carried (or, where the format
	// cannot move, drawn at its initial state, and said so).
	d, anims, err := export.PrepareSVG(ctx, b.Doc(), opts)
	if err != nil {
		return nil, err
	}
	e.warn(anims.Warnings)
	var notes []string
	defer func() { e.warn(anims.Describe(kind, notes...)) }()
	var buf bytes.Buffer
	if o.pdfRasterFormat != "" {
		f, err := rasterFormat(o.pdfRasterFormat)
		if err != nil {
			return nil, fmt.Errorf("--pdf-raster-format: %w", err)
		}
		o.pdfRasterFormat = f
		if !o.pdfRaster {
			return nil, fmt.Errorf("--pdf-raster-format needs --pdf-raster")
		}
	}
	if o.pdfFragments && o.pdfRaster {
		return nil, fmt.Errorf("--pdf-fragments needs the vector PDF: --pdf-raster draws each page as one image of the slide")
	}
	switch kind {
	case "pdf":
		pdf := export.NewPDFWith(d, o.pdfOptions())
		var err error
		if o.pdfRaster && o.pdfRasterFormat == "jpeg" {
			// Lossy and small: each page is the JPEG the slide was encoded
			// to (--jpeg-quality), embedded untouched.
			err = export.EachEncoded(ctx, d, opts, "jpeg", func(_ int, data []byte) error {
				return pdf.AddJPEG(data)
			})
		} else if o.pdfRaster {
			// The escape hatch: every page one image, as before vectors.
			err = export.Each(ctx, d, opts, func(_ int, img *image.RGBA) error {
				pdf.Add(img)
				return nil
			})
		} else if o.pdfFragments {
			// A page for each step of a fragmented slide, as Beamer's overlays.
			err = export.EachSteps(ctx, d, opts, func(_ int, steps []*engine.PageLayout) error {
				return pdf.AddSteps(steps)
			})
		} else {
			err = export.EachLayout(ctx, d, opts, func(_ int, l *engine.PageLayout) error {
				return pdf.AddLayout(l)
			})
		}
		if err != nil {
			return nil, err
		}
		if err := pdf.Write(&buf); err != nil {
			return nil, err
		}
	case "pptx":
		pptx := export.NewPPTX(d)
		var err error
		if o.pptxRaster {
			// One picture a slide, PNG-encoded by the worker that rendered it.
			err = export.EachEncoded(ctx, d, opts, "png", func(_ int, png []byte) error {
				pptx.Add(png)
				return nil
			})
		} else {
			pptx.SVG = anims
			err = export.EachSteps(ctx, d, opts, func(_ int, steps []*engine.PageLayout) error {
				return pptx.AddSteps(steps)
			})
		}
		if err != nil {
			return nil, err
		}
		notes = pptx.Warnings
		if err := pptx.Write(&buf); err != nil {
			return nil, err
		}
	case "odp":
		odp := export.NewODP(d)
		var err error
		if o.odpRaster {
			err = export.EachEncoded(ctx, d, opts, "png", func(_ int, png []byte) error {
				odp.Add(png)
				return nil
			})
		} else {
			odp.SVG = anims
			err = export.EachSteps(ctx, d, opts, func(_ int, steps []*engine.PageLayout) error {
				return odp.AddSteps(steps)
			})
		}
		if err != nil {
			return nil, err
		}
		notes = odp.Warnings
		if err := odp.Write(&buf); err != nil {
			return nil, err
		}
	case "image":
		if len(d.Slides) == 0 {
			return nil, fmt.Errorf("%s: the deck has no slide", path)
		}
		// Only the first slide is written, so only it is rendered.
		first := *d
		first.Slides = d.Slides[:1]
		kind = "image"
		if err := export.Each(ctx, &first, opts, func(_ int, img *image.RGBA) error {
			return encode(&buf, img, imgFormat, opts)
		}); err != nil {
			return nil, err
		}
	default:
		return nil, fmt.Errorf("cannot export %q as one document", format)
	}
	return buf.Bytes(), nil
}

// exportDeck renders the deck with go-webengine and writes images or a PDF.
func exportDeck(e env, o *options, src []byte, path string, cfg slides.Config, format string) error {
	b, err := slides.Render(src, cfg, deck.FrameBox)
	if err != nil {
		return err
	}
	e.warn(b.Warnings)
	opts, err := o.exportOptions(path, format)
	if err != nil {
		return err
	}
	base := o.base(path)
	kind, imgFormat, _ := strings.Cut(format, ":")
	// one warning for the transitions the format has no exact equivalent for
	e.warn(export.Substitutions(b.Doc(), kind))
	if kind != "images" {
		data, err := exportBytes(e, o, b, opts, path, format)
		if err != nil {
			return err
		}
		n, name := len(b.Slides), "."+kind
		if kind == "image" {
			n, name = 1, "."+ext(imgFormat)
		}
		return o.emit(e, path, or(o.output, base+name), data, n)
	}
	// The slides are rendered a few at a time and each image is written as
	// soon as it is its turn, so that a deck is never held as images.
	// One file per slide: deck.001.png, deck.002.png, ...
	prefix := base
	if o.output != "" && o.output != "-" {
		prefix = strings.TrimSuffix(o.output, filepath.Ext(o.output))
	}
	if err := os.MkdirAll(filepath.Dir(prefix), 0o755); err != nil {
		return err
	}
	d, anims, err := export.PrepareSVG(e.ctx, b.Doc(), opts)
	if err != nil {
		return err
	}
	e.warn(anims.Warnings)
	e.warn(anims.Describe("image"))
	// Each image is encoded by the worker that rendered it.
	if err := export.EachEncoded(e.ctx, d, opts, imgFormat, func(i int, data []byte) error {
		name := fmt.Sprintf("%s.%03d.%s", prefix, i+1, ext(imgFormat))
		return os.WriteFile(name, data, 0o644)
	}); err != nil {
		return err
	}
	fmt.Fprintf(e.stderr, "slides: %s => %s.%03d.%s ... (%d slides)\n", path, prefix, 1, ext(imgFormat), len(b.Slides))
	return nil
}

func encode(buf *bytes.Buffer, img image.Image, format string, opts export.Options) error {
	if format == "jpeg" {
		return export.JPEG(buf, img, opts)
	}
	return export.PNG(buf, img)
}

func ext(format string) string {
	if format == "jpeg" {
		return "jpg"
	}
	return format
}

// emit writes one output file, or standard output for "-".
func (o *options) emit(e env, src, name string, data []byte, slides int) error {
	if name == "-" {
		_, err := e.stdout.Write(data)
		return err
	}
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(name, data, 0o644); err != nil {
		return err
	}
	fmt.Fprintf(e.stderr, "slides: %s => %s (%d slides)\n", src, name, slides)
	return nil
}

func or(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
