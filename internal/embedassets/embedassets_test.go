package embedassets

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-slides/slides/diag"
)

func write(t *testing.T, root, name, content string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func b64(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }

func TestEmbed(t *testing.T) {
	root := t.TempDir()
	write(t, root, "logos/a b.png", "PNGDATA")
	write(t, root, "theme/images/bg.jpg", "JPGDATA")
	write(t, root, "sprite.svg", "<svg/>")
	page := `<img src="logos/a%20b.png" alt="x"><img src='sprite.svg#icon'>` +
		`<style>section{background:url("theme/images/bg.jpg") center}</style>` +
		`<section style="background-image:url(&quot;theme/images/bg.jpg&quot;)"></section>` +
		`<img src="https://example.org/a.png"><img src="data:image/png;base64,AAAA"><a href="#x">` +
		`<p style="mask:url(#m)">` + `<img src="gone.png">`
	got, warns, err := Embed(page, Options{Root: root})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`<img src="data:image/png;base64,` + b64("PNGDATA") + `" alt="x">`,
		`<img src='data:image/svg+xml;base64,` + b64("<svg/>") + `#icon'>`,
		`url("data:image/jpeg;base64,` + b64("JPGDATA") + `")`,
		`url(&quot;data:image/jpeg;base64,` + b64("JPGDATA") + `&quot;)`,
		`src="https://example.org/a.png"`,
		`src="data:image/png;base64,AAAA"`,
		`url(#m)`,
		`src="gone.png"`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %.120s\nin %.600s", want, got)
		}
	}
	if len(warns) != 1 || !strings.Contains(warns[0], "gone.png") {
		t.Errorf("warnings %q", warns)
	}
}

func TestEmbedRefusals(t *testing.T) {
	parent := t.TempDir()
	root := filepath.Join(parent, "deck")
	write(t, root, "ok.png", "x")
	write(t, parent, "secret.txt", "S")
	if err := os.Symlink(filepath.Join(parent, "secret.txt"), filepath.Join(root, "link.png")); err != nil {
		t.Skip("no symlinks:", err)
	}
	for name, page := range map[string]string{
		"dotdot":   `<img src="../secret.txt">`,
		"absolute": `<img src="` + filepath.ToSlash(filepath.Join(parent, "secret.txt")) + `">`,
		"symlink":  `<img src="link.png">`,
		"css":      `<style>a{background:url(../secret.txt)}</style>`,
		"file:":    `<img src="file://` + filepath.ToSlash(filepath.Join(parent, "secret.txt")) + `">`,
	} {
		out, _, err := Embed(page, Options{Root: root})
		if err == nil || diag.CodeOf(err) != "embed.blocked" || out != "" {
			t.Errorf("%s: %q, %v", name, out, err)
		}
	}
}

func TestEmbedLimit(t *testing.T) {
	root := t.TempDir()
	write(t, root, "a.png", strings.Repeat("a", 600))
	write(t, root, "b.png", strings.Repeat("b", 600))
	if _, _, err := Embed(`<img src="a.png">`, Options{Root: root, Limit: 1000}); err != nil {
		t.Fatal(err)
	}
	// each file fits, the two do not: the total is what is bounded
	_, _, err := Embed(`<img src="a.png"><img src="b.png">`, Options{Root: root, Limit: 1000})
	if diag.CodeOf(err) != "embed.limit" {
		t.Errorf("total over the limit: %v", err)
	}
	// the same file twice counts twice
	_, _, err = Embed(`<img src="a.png"><img src="a.png">`, Options{Root: root, Limit: 1000})
	if diag.CodeOf(err) != "embed.limit" {
		t.Errorf("twice: %v", err)
	}
	if _, _, err := Embed(`<img src="a.png">`, Options{Root: root, Limit: 599}); diag.CodeOf(err) != "embed.limit" {
		t.Errorf("one file over: %v", err)
	}
	if _, _, err := Embed("x", Options{}); diag.CodeOf(err) != "embed.root" {
		t.Errorf("no root: %v", err)
	}
}

func TestEmbedNotARegularFile(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "dir.png"), 0o755); err != nil {
		t.Fatal(err)
	}
	_, _, err := Embed(`<img src="dir.png">`, Options{Root: root})
	if diag.CodeOf(err) != "embed.blocked" || !strings.Contains(err.Error(), "regular") {
		t.Errorf("a directory: %v", err)
	}
}

// what is not a local file is left as written, and says nothing
func TestEmbedLeavesTheRest(t *testing.T) {
	root := t.TempDir()
	page := `<img src=""><img src=" "><img src="#x"><img src="//cdn.example/x.png"><img src="%zz">` +
		`<p style="a:url(#m);b:url()"><img src="mailto:a@b"><img src="blob:x">`
	out, warns, err := Embed(page, Options{Root: root})
	if err != nil || out != page || len(warns) != 0 {
		t.Errorf("%q %v %v", out, warns, err)
	}
}

// the first error is the one reported, whatever follows it
func TestEmbedFirstErrorWins(t *testing.T) {
	parent := t.TempDir()
	root := filepath.Join(parent, "deck")
	write(t, root, "big.png", strings.Repeat("b", 100))
	write(t, parent, "x.png", "x")
	_, _, err := Embed(`<img src="../x.png"><img src="big.png">`, Options{Root: root, Limit: 10})
	if diag.CodeOf(err) != "embed.blocked" {
		t.Errorf("%v", err)
	}
}

func TestEmbedBadRootAndUnreadable(t *testing.T) {
	if _, _, err := Embed("x", Options{Root: filepath.Join(t.TempDir(), "nope")}); diag.CodeOf(err) != "embed.root" {
		t.Errorf("a root that does not exist: %v", err)
	}
	root := t.TempDir()
	write(t, root, "locked.png", "L")
	if err := os.Chmod(filepath.Join(root, "locked.png"), 0); err != nil {
		t.Fatal(err)
	}
	if f, err := os.Open(filepath.Join(root, "locked.png")); err == nil {
		f.Close() // running as root: nothing is unreadable
		return
	}
	if _, _, err := Embed(`<img src="locked.png">`, Options{Root: root}); err == nil {
		t.Error("an unreadable file is not an error")
	}
}

func TestMediaType(t *testing.T) {
	for name, want := range map[string]string{
		"a.PNG": "image/png", "a.svg": "image/svg+xml", "a.woff2": "font/woff2",
		"a.css": "text/css; charset=utf-8", "a.zzz": "text/plain; charset=utf-8",
	} {
		if got := mediaType(name, []byte("hello")); got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
	if got := mediaType("a.zzz", []byte{0, 1, 2, 3}); got != "application/octet-stream" {
		t.Errorf("sniffed: %q", got)
	}
}

// FuzzEmbed: whatever the page says, Embed neither panics nor reads past the
// root (a reference outside it is the error, not a read).
func FuzzEmbed(f *testing.F) {
	for _, s := range []string{`<img src="a.png">`, `url(&quot;a.png`, `src='../x'`, `url(`, `src=""`, `url(%zz)`, `<img src="a.png#f">`, `url( 'a.png' )`} {
		f.Add(s)
	}
	root := f.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a.png"), []byte("A"), 0o644); err != nil {
		f.Fatal(err)
	}
	f.Fuzz(func(t *testing.T, page string) {
		out, _, err := Embed(page, Options{Root: root, Limit: 1 << 10})
		if err == nil && out == "" && page != "" {
			t.Fatal("no error and no page")
		}
	})
}
