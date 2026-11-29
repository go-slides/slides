package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// --embed-assets makes the page one file: the image of a slide and the url()
// of the theme CSS, resolved against the deck's directory (the CSS is inlined
// in the page), come in as data: URLs.
func TestEmbedAssets(t *testing.T) {
	dir := t.TempDir()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.MkdirAll(filepath.Join(dir, "theme", "images"), 0o755))
	must(os.WriteFile(filepath.Join(dir, "theme", "images", "bg.png"), []byte("BGPNG"), 0o644))
	must(os.WriteFile(filepath.Join(dir, "logo.png"), []byte("LOGOPNG"), 0o644))
	must(os.WriteFile(filepath.Join(dir, "theme", "t.css"), []byte("/* @theme t */\nsection.x{background:url(\"theme/images/bg.png\")}\n"), 0o644))
	deck := filepath.Join(dir, "deck.md")
	must(os.WriteFile(deck, []byte("---\ntheme: t\n---\n\n![w:50](logo.png)\n"), 0o644))

	plain, _, err := run(t, "build", deck, "-o", "-", "--theme-set", filepath.Join(dir, "theme", "t.css"), "--allow-local-files")
	if err != nil || !strings.Contains(plain, `src="logo.png"`) || !strings.Contains(plain, "theme/images/bg.png") {
		t.Fatalf("without --embed-assets: %v\n%.500s", err, plain)
	}
	out, _, err := run(t, "build", deck, "-o", "-", "--theme-set", filepath.Join(dir, "theme", "t.css"), "--allow-local-files", "--embed-assets")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, `src="logo.png"`) || strings.Contains(out, "theme/images/bg.png") || !strings.Contains(out, "data:image/png;base64,") {
		t.Errorf("the files are not embedded: %.800s", out)
	}
	// a picture outside the deck's directory is refused, not read
	outside := filepath.Join(dir, "deck2")
	must(os.MkdirAll(outside, 0o755))
	must(os.WriteFile(filepath.Join(outside, "d.md"), []byte("![](../logo.png)\n"), 0o644))
	if _, _, err := run(t, "build", filepath.Join(outside, "d.md"), "-o", "-", "--allow-local-files", "--embed-assets"); err == nil || !strings.Contains(err.Error(), "outside") {
		t.Errorf("a picture outside the deck's directory: %v", err)
	}
	// refused: without --allow-local-files, another format, a bad limit
	for _, args := range [][]string{
		{"build", deck, "-o", "-", "--embed-assets"},
		{"build", deck, "-o", "-", "--embed-assets", "--allow-local-files", "--pdf"},
		{"build", deck, "-o", "-", "--embed-assets", "--allow-local-files", "--embed-limit", "0"},
		{"build", deck, "-o", "-", "--embed-assets", "--allow-local-files", "--embed-limit", "2000000"},
	} {
		if _, _, err := run(t, args...); err == nil {
			t.Errorf("%v accepted", args)
		}
	}
}
