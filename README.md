<p align="center"><img src="https://raw.githubusercontent.com/go-slides/brand/main/social/go-slides-slides.png" alt="go-slides/slides" width="720"></p>

# go-slides/slides

[![Docs](https://img.shields.io/badge/docs-hugo%20%2B%20hextra-4F46E5)](https://go-slides.github.io/docs/)
[![CI](https://github.com/go-slides/slides/actions/workflows/ci.yml/badge.svg)](https://github.com/go-slides/slides/actions/workflows/ci.yml)
[![pkg.go.dev](https://img.shields.io/badge/pkg.go.dev-slides-007d9c?logo=go&logoColor=white)](https://pkg.go.dev/github.com/go-slides/slides)
![go](https://img.shields.io/badge/Go-1.27.3%2B-00ADD8?logo=go&logoColor=white)
![cgo](https://img.shields.io/badge/CGO-0-555)
[![release](https://img.shields.io/github/v/release/go-slides/slides)](https://github.com/go-slides/slides/releases)
[![license](https://img.shields.io/badge/license-BSD--3--Clause-blue)](./LICENSE)

🌐 **[Website](https://go-slides.github.io)** · 📚 **[Documentation](https://go-slides.github.io/docs/)**

Marp-compatible slide decks in pure Go (no cgo, no Node, no browser), with
two additions:

- **Go templates in slides.** `{{ .title }}`, `{{ range }}` loops that
  generate slides, `{{ page }}` / `{{ total }}`, `{{ include "part.md" }}`.
- **Slide kinds.** A slide says what it *is* (`kind: title`) instead of
  repeating how it looks. A kind is a named preset of header, footer, page
  numbering, class and background.

```markdown
---
theme: gaia
paginate: true
footer: "{{ .title }} — {{ page }}/{{ total }}"
title: Quarterly review
kind: content
data:
  topics: [Revenue, Hiring, Roadmap]
---

<!-- _kind: title -->

# {{ .title }}

{{ range .topics }}
---

## {{ . }}
{{ end }}
```

```sh
go install github.com/go-slides/slides/cmd/slides@latest
slides deck.md            # writes deck.html
```

## Marp compatibility

The deck format is [Marp](https://marp.app)'s: [Marpit](https://marpit.marp.app)
directives and [Marp Core](https://github.com/marp-team/marp-core)'s flavour of
CommonMark. Its behaviour was ported from the Marpit and Marp Core sources
rather than from their documentation. Every case below is pinned by a test
against output that marp-cli 4.5.1 (Marp Core 4.4.0) produced; see
[`testdata/oracle`](testdata/oracle).

- Slides split at `---`, or at the headings that `headingDivider` names.
- Global, local and spot (`_name`) directives, from the front matter or from
  HTML comments. Loose YAML is on, as in Marp Core: `backgroundColor: #eee`
  is a colour, not a comment.
- `header`, `footer` (inline Markdown), `paginate` (`true`, `false`, `hold`,
  `skip`), `class`, `color`, and the `background*` directives.
- The image syntax: `w:` / `h:`, CSS filters, `![bg]` backgrounds. Several
  backgrounds and split backgrounds (`bg left:40%`) render as layers, as in
  Marp's inline SVG mode.
- Fragmented lists (`*` and `1)`), speaker notes (the comments that are not
  directives), and `<style>` / `<style scoped>`.
- Marp Core's built-in `default`, `gaia` and `uncover` themes, the `size`
  directive (`16:9`, `4:3`), custom themes (`@theme`, `@import`, `@size`).
- GFM tables, strikethrough, URL linkify, line breaks as `<br>`, heading ids
  slugged as Marp Core does them.
- Emoji shortcodes and Unicode emoji as Twemoji images (see [Emoji](#emoji)).
- Raw HTML filtered through Marp Core's allowlist; `--html` allows it all.

`slides expand` writes a deck back out as plain Marp Markdown, with templates
expanded and kinds replaced by the directives they stand for, so marp-cli and
the Marp editor extensions render it the same way. The kinds test renders the
expanded deck with Marp and requires the same HTML as `slides` produces for
the original.

## Templates

The deck body is one Go [`text/template`](https://pkg.go.dev/text/template),
executed before the Markdown is parsed. Its data (the dot) is the front
matter, overlaid by the front matter's `data:` mapping, then by `data` in
`slides.yaml`, `--data` files and `--set key=value` flags. A missing key is an
error that names the file and line, rather than printing `<no value>`.

| | |
|---|---|
| `{{ page }}`, `{{ total }}` | the page number and the last page number, as Marp counts them (`skip` and `hold` slides do not advance it) |
| `{{ include "file.md" }}` | another file, expanded with the same data |
| `now`, `date`, `env` | `{{ now \| date "2006-01-02" }}`, `{{ env "USER" }}` |
| `{{ git "describe" }}` | the deck's own version, from the git repository that holds the deck file: `v1.0.0`, or `v1.0.0-3-ge8e4cec` after three more commits, with `-dirty` appended when the worktree differs from HEAD |
| strings | `upper lower title trim replace split join contains hasPrefix hasSuffix repeat quote` |
| values | `default seq add sub mul list dict merge` |

#### Printing the deck's version

`footer: '{{ git "describe" }}'` prints the tag and commit a deck was built
from, so a PDF cannot claim a version it was not made from. The verbs are
`describe` (as `git describe --tags`, plus `-dirty`), `tag` (the tag on HEAD),
`commit` (the 7-character commit name) and `dirty` (`true` or `false`; usable as
`{{ if git "dirty" }}`). It works in the HCL front matter too: `git("describe")`.
It reads the repository of the deck **file**, not of the working directory
(an included file asks about its own). Where there is no repository or no tag
the build fails with `git.norepo` or `git.notag` naming the file and line; a
second argument is the explicit fallback, `{{ git "describe" "unversioned" }}`
(not for `dirty`). Any other verb is `git.verb`; a repository that is damaged or
past a bound is `git.unreadable` or `git.limit`; a WebAssembly build (the
browser) answers `git.unavailable`.

**Overriding it.** `--set git.describe=v2.0.0`, `--set git.tag=v2.0.0`,
`--set git.commit=abcdef0` and `--set git.dirty=false` make the matching
`git "<verb>"` answer that value **without reading the repository**, in the
templates and in the HCL front matter: for a build from a tarball, or in a CI
job whose checkout is not the version to print. Each verb is overridden on its
own, the others are still read (or fail with `git.norepo`). The values are
checked: `describe` and `tag` are 1 to 256 bytes with no control character,
`commit` is 4 to 64 hexadecimal digits, `dirty` is `true` or `false`; another
`git.` key, or a bad value, is `git.override`. A deck that wrote
`{{ or (index . "version") (git "describe") }}` keeps working, and can drop it.

The deck is untrusted, and so is the repository around it: **the git binary is
never run**, since a `.git/config` can make `git status` execute a program
(`core.fsmonitor`). The repository is read in Go: references, packed refs,
annotated tags, `.git` files (worktrees) and the index. A worktree is dirty when
the index differs from HEAD, a path is conflicted or added with `-N`, or a
tracked file differs from the index: first by stat data (size, mtime, mode),
then, when that does not settle it or the entry is racily clean, by hashing the
file with no filter or hook applied (so a repository that converts line endings
reads as dirty, never as clean when it is not). A tracked path reached through
a symlink out of the worktree counts as changed. Untracked files do not count,
as in `git describe --dirty`. Bounds: 200 000 paths, a 64 MiB index, 16 MiB per
object, 200 000 commits walked, 100 000 tags, 256 MiB of files hashed, and the
template's 10-second deadline.

Front-matter values and kind definitions are templates too, so
`footer: "{{ .title }} — {{ page }}"` numbers every slide.

A deck is untrusted input (a shared link, a repository one opens), so what a
template can multiply is bounded, and a deck past a bound is refused with a
coded error, not run (go-slides#67: a deck that included itself overflowed the
stack). A file that includes itself, directly or through others
(`a.md → b.md → a.md`), is refused (`include.cycle`); includes may nest 16
deep, a deck may make 10 000 in all and read 8 MiB through them
(`include.limit`). A template may write 16 MiB, `seq` may be 1 048 576 long
and all the `seq`s of a deck 4 194 304 items, `repeat`, `replace` and
`printf` may not make more than 16 MiB, and `printf` takes no width above
65 536 (`template.limit`). Loops are counted as they run: a template may make
1 048 576 loop iterations and template calls in all (a `range` over data lists
nested `{{ range .a }}{{ range $.a }}`, which writes nothing and calls no
function, is refused after that many steps, as is a template that calls itself)
and may run for 10 seconds (`template.limit`). A kind may not extend itself,
nor through a chain of more than 64 kinds (`kind.cycle`). Markdown may not
start a line with more than 100 `>` or 1 024 columns of indentation
(`deck.limit`). A template that calls itself through `define` and `template` is
also stopped by `text/template`'s own depth limit (an error). Data files are
read once and cannot include each other.

Code is left alone. Text inside fenced code blocks and inline code spans is
never interpreted, so a slide about Go templates can show `{{ .Name }}` as it
is. Front matter `template: code` interpolates code too, and
`template: false` turns templates off. `delims: ["<%", "%>"]` changes the
delimiters.

## Kinds

```yaml
kinds:
  title:              # redefines a built-in kind
    class: lead
    paginate: false
    header: ""
    footer: ""
  quote:
    extends: blank    # starts from another kind
    class: invert
    backgroundColor: "#111"
```

- `kind: name` applies a kind like a local directive: to this slide and to the
  ones after it. `_kind: name` applies it to one slide.
- Switching kinds first clears what the previous kind set, so a class or a
  footer never leaks from one kind into the next.
- Directives written by hand always win over the kind. They carry over to the
  following slides as Marp's local directives do, kind switches included.
- A kind accepts the local directives: `backgroundColor`, `backgroundImage`,
  `backgroundPosition`, `backgroundRepeat`, `backgroundSize`, `class`,
  `color`, `footer`, `header`, `paginate`. It also accepts `extends`.
- Each slide carries `data-kind="<name>"`, so a theme can style a kind
  directly.

Built-in kinds: `title` (class `lead`, no header, footer or page number),
`section` (class `lead`), `content` (the deck's defaults) and `blank`
(nothing around the content). Only the gaia theme defines `lead`; with the
other themes, give `title` and `section` a class your theme knows.

Kinds come from, in increasing priority: the built-ins, `slides.yaml`,
`--kinds` files, and the deck's front matter `kinds:` key. That key takes either
a mapping or the path of a file, or a list of paths, so several decks can share
one file. `slides kinds deck.md` lists what a deck can use; with `--json`
(in v0.6.0), as a list of `{name, extends, directives: [{key, value}]}`, the
directives resolved through `extends`.

## Theme packages

A theme package is one file, `<name>.gsta.xz` (Go-Slides Theme Archive): a tar
archive (ustar or pax) compressed with xz, with `theme.hcl` at its root and the
files it declares. It carries a theme's CSS, its
fonts, its logos and backgrounds, and slide kinds, with a name, a version and a
licence, so that a theme can be passed around and installed.

```hcl
# theme.hcl
theme {
  name        = "acme"
  version     = "1.0.0"                 # semantic version
  description = "Example theme"
  authors     = ["go-slides contributors"]
  license     = "MIT"                   # SPDX expression
  homepage    = "https://go-slides.github.io"
  extends     = "default"               # the base theme: built in, installed, or a sibling file
  min_slides  = "0.18.0"                # oldest go-slides it works with
}

css "theme.css" {}                      # in order; sha256 = "…" is optional

font "Roboto Mono" {
  weight  = 400                         # or "100 900"
  style   = "normal"
  file    = "fonts/RobotoMono-Regular.ttf"
  license = "OFL-1.1"                   # required for a font
}

asset "logo" { file = "assets/logo.svg" }

kind "acme-title" {                     # optional slide kinds
  class    = "lead"
  paginate = "false"
}
```

The CSS refers to fonts and assets by their path in the package, relative to the
CSS file: `background: url(assets/logo.svg)`. On loading, each such reference
becomes a `data:` URL, so the page is self-contained. A font block becomes an
`@font-face`. A package may also carry `LICENSE`, `NOTICE` and `README` files;
any other file that `theme.hcl` does not declare is refused.

```
slides theme pack dir               write dir/theme.hcl and its files as <name>.gsta.xz
slides theme verify file            run every check on a package
slides theme install file           check it, then install it for the current user
slides theme list                   the installed packages
slides theme remove name
```

**Where a `url()` in a plain theme CSS file points.** A theme given as a CSS file
(`--theme-set theme/audition.css`, not a package) is inlined in the page's
`<style>`, so a relative `url()` in it is resolved against the **deck's
directory**, not the CSS file's: `url("theme/images/a.jpg")` in
`theme/audition.css` is the file `theme/images/a.jpg` next to `deck.md`. This is
what CSS Values and Units Level 4, 4.5.1 says of a style sheet embedded in a
document ("the base URL associated with their container"), and what marp-cli
does, since it inlines the theme too; it is not a bug, and it is not changed. A
linked style sheet would resolve against its own URL. A package (above) is the
other rule: relative to the CSS file in the package. `--embed-assets` (HTML)
follows the same base.

Installed packages are in `go-slides/themes` under `os.UserConfigDir()`
(`~/Library/Application Support`, `$XDG_CONFIG_HOME` or `~/.config`, `%AppData%`).
A deck's `theme: acme` (and `--theme acme`) finds an installed package, after the
built-in themes and `--theme-set`; `--theme acme.gsta.xz` and
`--theme-set acme.gsta.xz` use a file directly. The slide kinds of a package
apply with `--theme file.gsta.xz`, `--theme name` or a front matter
`theme: name` (the package must be installed); the deck's own kinds win over
them.

A package's `extends` names its base theme, looked for in this order: built in
(or given with `--theme-set`), then installed, then a sibling `<base>.gsta.xz` in
the same directory as the package file, so that a family of themes (one base,
several small children) can be tried straight from its files. The error names
the three places searched. A chain of packages is at most 8 long, and a cycle is
refused (`theme.meta`).

A package is untrusted input, and every reader (`pack`, `verify`, `install`,
`--theme`, a build) checks it the same way, refusing with a coded error
(`theme.archive`, `theme.limit`, `theme.meta`, `theme.css`, `theme.svg`,
`theme.font`, `theme.checksum`, `theme.version`):

- **Archive.** One xz stream, read by go-compressions/xz, whose window grows
  with the data and is never over the dictionary bound. In the tar: no `..`,
  absolute path, drive letter or backslash in a name; only regular files and
  directories (no symbolic or hard link, device or FIFO); no duplicate name
  (compared without case); only ustar and pax headers (no GNU extension, no
  sparse file), a pax header of at most 8 KiB. Sizes are what is read, not what
  a header declares.
- **Bounds.** At most 16 MiB archive, 256 entries, 8 MiB an entry, 24 MiB
  inflated, an xz dictionary of 16 MiB, an inflated stream of at most 100 times
  the archive's size (64 KiB or more), `theme.hcl` at most 64 KiB and 32
  brackets deep, 1 MiB of CSS a file, 4 MiB a font or an image.
- **`theme.hcl`** is HCL's native syntax with literal values only: no function,
  variable, `file()` or `env()`. A name is lower-case letters, digits and dashes,
  and not `default`, `gaia` or `uncover`.
- **CSS.** No `@import`, no `@import-theme` (use `extends`), no `image-set()`,
  `src()` or other function that loads a resource, no backslash escape outside a
  string, no `</style`. A `url()` is a `#fragment`, a `data:` image or font, or a
  declared file of the package, never one that leaves it.
- **SVG.** No `script`, `foreignObject`, frame, embed, `set`, DOCTYPE or event
  handler; an `href` is a `#fragment`; no `url()` that leaves the file.
- **Fonts and images** are parsed; a font must be a font, an image must match its
  extension.
- **Checksums.** A declared `sha256` must match.

`testdata/themes/acme` is a small example.

## HCL

Everywhere `slides` reads YAML, it also reads
[HCL2](https://github.com/hashicorp/hcl/blob/main/hclsyntax/spec.md)'s native
syntax, for its expressions and functions:

| where | YAML | HCL |
|---|---|---|
| front matter | `---` … `---` | `---hcl` … `---` |
| configuration | `slides.yaml` | `slides.hcl` (looked up first) |
| kinds files | `--kinds kinds.yaml`, `kinds: kinds.yaml` | any file named `*.hcl` |
| data files | `--data data.yaml` / `.json` | any file named `*.hcl` |

```hcl
---hcl
theme    = "gaia"
paginate = true
title    = "Quarterly review"
data = {
  company = "ACME"
  quarter = 3
}
header = format("%s — Q%d", data.company, data.quarter)
footer = "${upper(data.company)} · ${page()}/${total()}"
date   = formatdate("D MMMM YYYY", now())

kind "chapter" {
  extends = "section"
  class   = ["lead", "invert"]
}
---

# {{ .title }}
```

- **Attributes** are the YAML keys under the same names: Marp's directives
  (`theme`, `paginate`, `header`, `footer`, `class`, `backgroundColor`, …),
  the metadata (`title`, `author`, …), `template`, `delims`, `kinds` (file
  paths) and `data`, an object. `kind "<name>" { … }` blocks define kinds,
  in a front matter, in `slides.hcl` and in kinds files. `slides.hcl` takes
  `themes`, `html`, `lang`, `data` and `kinds` attributes besides.
- **Values** reach the directives in the string forms YAML gives them
  (`true` is `"true"`, a list of classes is a list), so a directive behaves
  the same whichever syntax set it. `null` leaves a directive unset. `data`
  keeps its types: in templates an integral number is an `int`, others a
  `float64`, and lists and objects stay lists and maps.
- **Variables**: `data` is the template data — the front matter's own `data`
  overlaid by `slides.hcl`'s, `--data` files and `--set` — so
  `"${data.company}"` works wherever `{{ .company }}` would. Front-matter
  attributes may reference `data.*` but not each other; spot directives
  (`_class`…) are not HCL identifiers, so write them in a comment.
- **Functions**: `page()` and `total()` (the page number and the last page
  number, as `{{ page }}` and `{{ total }}`), `now()` and `timestamp()`
  (RFC 3339, local and UTC), `env(name)`, and `file(path)`, which reads a
  UTF-8 text file of at most 1 MiB relative to the deck or configuration
  file. From go-cty's standard library: `abs ceil floor log max min parseint
  pow signum`, `chomp format formatlist join lower regex regexall
  regexreplace replace split strlen strrev substr title trim trimprefix
  trimspace trimsuffix upper`, `chunklist coalesce coalescelist compact
  concat contains distinct element flatten keys length lookup merge range
  reverse slice sort values zipmap`, `csvdecode jsondecode jsonencode`,
  `formatdate timeadd`. None reaches the network.
- An HCL value is final: Go templates do not run over it a second time. The
  deck body stays a Go template.
- **Errors** carry HCL's diagnostics, positioned in the deck file itself.
  `footer = data.compnay` on the deck's fourth line gives
  `deck.md:4:14: Unsupported attribute: This object does not have an
  attribute named "compnay".`
- **Marp** reads `---hcl` as the start of a front matter too (its rule opens
  on any first line beginning with three dashes) and, the block not being a
  YAML mapping, applies none of it:
  [`testdata/oracle/hcl-frontmatter.md`](testdata/oracle/hcl-frontmatter.md)
  pins this against Marp Core. `slides expand` writes the front matter back
  as YAML, so the expanded deck is plain Marp.
- Directive comments (`<!-- class: invert -->`) stay YAML, as in Marp.

## Command line

```
slides [build] [flags] deck.md...  write the presentation as HTML
slides [build] [flags] -I dir      ... every deck under dir, mirrored under -o
slides expand  [flags] deck.md     print plain Marp Markdown
slides notes   [flags] deck.md     print the speaker notes
slides kinds   [flags] deck.md     list the kinds and what they set
slides themes  [--theme-set ...]   list the themes
slides theme   pack|verify|install|list|remove   theme packages (*.gsta.xz)
slides version                     print the version (also --version)
slides completion bash|zsh|fish|powershell
```

Flags may come before or after the deck. `slides <command> --help` lists a
command's flags. `build` takes several decks, a directory (its decks, found
recursively) or a pattern — `*`, `?`, `[a-z]`, `{md,txt}` and `**` (any number
of directories, in v0.7.0), as marp-cli's glob reads them, quoted so that the
shell leaves them to `slides`: no dot files, no `node_modules`, and what matches is
converted whatever its extension; `-o` then needs `-I`, or `-`. Unlike marp-cli, standard
input is read only for `-`, not whenever it is a pipe.

| flag | commands | |
|---|---|---|
| `-o`, `--output file` | build, expand, notes | output file; `-` for standard output (build defaults to `deck.html` next to the deck) |
| `--template bespoke\|bare` | build | the HTML page's template: `bespoke` (default: presenting script, on-screen controller, transitions) or `bare` (the slides stacked, as `--bare`) |
| `--bespoke.osc`, `--bespoke.progress`, `--bespoke.transition` | build | the bespoke template's options, marp-cli's defaults: the controller **on**, the progress bar **off** (it was always shown before), transitions **on**; `=false` (or `--no-bespoke.osc`...) turns one off |
| `-c`, `--config-file file`, `--no-config-file` | build | marp-cli's configuration file, JSON or YAML, read from the working directory (`.marprc`, `.marprc.json`, `.marprc.yaml`, `package.json`'s `marp` key...), or the file named. The command line wins over it. `.js`/`.ts` ones are a program: said, not run. See below |
| `--browser`, `--browser-path`, `--browser-protocol`, `--browser-timeout` | build | accepted and ignored, with a warning: there is no browser to choose |
| `--pptx-editable`, `--no-parallel` | build | marp-cli's spellings of `--pptx` (always editable here) and `-P 1` |
| `-w`, `--watch` | build | build again when a deck, a `--theme-set` file, a kinds or data file or the configuration changes, and tell the open pages to reload (a socket on the loopback; see below) |
| `-s`, `--server dir` | build | serve `dir` (or `-I dir`): its decks converted on request — `deck.md` as HTML, `deck.md?pdf`, `?pptx`, `?png`, `?jpg`, `?notes` — an index of each directory, live reload of the pages. Listens on **127.0.0.1**, port 8080 or `$PORT` |
| `-p`, `--preview` | build | open the result in the default browser: the HTML pages with `--watch` (implied), the server with `--server` |
| `--host addr` | build | the address `--server` listens on (default `127.0.0.1`); anything else serves the directory to the network, with a warning |
| `--allowed-host name` | build | a reverse proxy's public host name that `--server` answers to (repeatable); the Host and Origin checks accept it and stay on |
| `-I`, `--input-dir dir` | build | convert the Markdown files (`.md`, `.mdown`, `.markdown`, `.markdn`) under `dir`, recursively, as marp-cli does — node_modules, dot directories and `UPPER.MD` left out. With `-o out/` each deck is written at its path under `dir`, mirrored under `out/` (`dir/sub/b.md` gives `out/sub/b.html`); without `-o`, next to the deck. Naming decks as well is an error |
| `-P`, `--parallel n` | build | decks built at once (default 5, at most the number of cores; 1 for one after the other). Messages stay together per deck; one failing deck does not stop the others and the exit status says how many failed |
| `--html` | build | allow all raw HTML |
| `--lang code` | build | the `lang` attribute when the deck sets none |
| `--bare` | build | stack the slides, without the presenting script |
| `--pdf` | build | write a PDF, one page per slide, with an outline — text and shapes as vectors (also chosen by `-o file.pdf`) |
| `--pdf-raster` | build | write the PDF with each page one image of the slide, as before the vector PDF |
| `--pdf-raster-format png\|jpeg` | build | with `--pdf-raster`: how a page is stored. `png` (the default) is lossless pixels; `jpeg` embeds the slide as a JPEG (DCTDecode, `--jpeg-quality`, 85 by default), lossy but about 4 times smaller on photographic slides (a 6-slide 1280×720 deck: 4.0 MB, 0.99 MB at quality 85, 0.72 MB at 70) |
| `--pdf-fragments` | build | write one PDF page for each step of a slide's fragmented list (`*` bullets), as Beamer's overlays do: the first page has none of the items, each next one an item more. **Off by default**, so the PDF is marp-cli's: a page a slide. Not with `--pdf-raster`. A tagged PDF repeats the slide's structure on each of its pages (`--pdf-tags=false` avoids it) |
| `--pdf-tags=false` | build | write the PDF without its structure tags (after v0.9.0 a vector PDF is tagged, for screen readers, and declares PDF/UA-1); `--no-pdf-tags` too |
| `--notes` | build | write the speaker notes as a text file, slides separated by `---` exactly as marp-cli does (also chosen by `-o file.txt`; the `notes` command prints them in another layout) |
| `--pdf-notes` | build | add each slide's speaker notes to its PDF page as a note annotation, as marp-cli does: a yellow Note icon bottom left, the deck's `author` as its title. Asks for a PDF when nothing else says what to write |
| `--pdf-outlines`, `--pdf-outlines.pages`, `--pdf-outlines.headings` | build | the PDF's bookmarks: "Page N" per slide (bold) and the slide's headings nested by level under it. **On by default here, off in marp-cli**: go-slides has always written an outline, it costs a few hundred bytes and makes a deck navigable. `=false` (or marp-cli's `--no-pdf-outlines`, `--no-pdf-outlines.pages`, `--no-pdf-outlines.headings`) turns it, or a part, off. A heading bookmark jumps to its slide; marp-cli also scrolls to the heading |
| `--pptx` | build | write an editable PowerPoint deck — text boxes, shapes, pictures, fonts embedded — with its speaker notes (also chosen by `-o file.pptx`) |
| `--pptx-raster` | build | write a PowerPoint deck of one picture per slide, at scale 2 by default, as marp-cli does |
| `--odp` | build | write an editable OpenDocument presentation, with its speaker notes (also chosen by `-o file.odp`) |
| `--odp-raster` | build | write an OpenDocument presentation of one picture per slide |
| `--images png\|jpeg` | build | write one image per slide: `deck.001.png`, … |
| `--image png\|jpeg` | build | write the first slide as an image (also chosen by `-o file.png` / `.jpg`) |
| `--jpeg-quality n` | build | JPEG quality, 1 to 100 (default 85) |
| `--image-scale n` | build | device pixels per CSS pixel for images and PDF (default 1) |
| `--allow-local-files` | build | let images and PDF read local files, from under the deck's directory only |
| `--embed-assets`, `--embed-limit MiB` | build (HTML) | make the page one file: every local file it names (`<img src>`, `poster`, CSS `url()` in the theme and in `style` attributes) becomes a `data:` URL ([RFC 2397](https://www.rfc-editor.org/rfc/rfc2397)). Needs `--allow-local-files`; a file outside the deck's directory (`../x`, an absolute path, a symlink out) is the error `embed.blocked`; the files together may weigh `--embed-limit` MiB (64), else `embed.limit`; `http(s):` and `data:` references are left; a missing file is a warning and stays as written. A deck's 3.9 MB of pictures gave a 2.8 MB page |
| `--theme name\|file.css\|file.gsta.xz` | build | override the deck's theme: a theme name (built in or an installed package), a CSS file (whatever `@theme` it declares), or a [theme package](#theme-packages); a directory is refused, use `--theme-set` |
| `--title`, `--description`, `--author`, `--keywords`, `--url`, `--og-image` | build | the page's metadata, over the deck's `title`, `description`, `author`, `keywords`, `url` and `image` directives, as in marp-cli. A deck with no title takes its first top-level heading's text; `--keywords` is comma-separated; an invalid `--url` is ignored with a warning |
| `--theme-set path` | all | a theme CSS file, a theme package (`*.gsta.xz`) or a directory of them (repeatable) |
| `--kinds file` | all | a YAML or HCL (`*.hcl`) file of kinds (repeatable) |
| `--data file`, `--set k=v` | all | template data: YAML, JSON or HCL (`*.hcl`) files (repeatable); `--set git.describe\|tag\|commit\|dirty=v` overrides the `git` function |
| `--no-template`, `--strict-yaml` | all | plain Marpit behaviour |
| `--config file`, `--no-config` | all | `slides.hcl`, else `slides.yaml`, is read from the deck's directory by default |

```yaml
# slides.yaml
kinds: kinds.yaml        # or a mapping, or a list of files
themes: [themes/acme.css]
data: {company: ACME}    # or file paths
html: false
lang: en
```

```hcl
# slides.hcl, the same in HCL
kinds  = "kinds.hcl"
themes = ["themes/acme.css"]
data   = { company = "ACME", year = 2026 }
html   = false
lang   = "en"
kind "quote" {
  extends = "blank"
  footer  = "${data.company} ${data.year}"
}
```

The HTML page is self-contained. Navigate with the arrow keys, Space and
PageUp/PageDown, `f` toggles full screen, a click advances, and the URL hash
names the slide. Fragments reveal one at a time. Printing gives one slide per
page.

## Transitions and the presenting page

`<!-- transition: fade 1s -->` (or `_transition:` for one slide) is marp-cli's
directive: a built-in name (`fade`, `slide`, `cover`, `cube`, `swipe`, `zoom`,
… 33 of marp-cli's, their keyframes generated from its bundle by
`internal/cmd/gentransitions`) and an optional duration. The `<section>`s carry
`data-transition` and `data-transition-back` as marp-cli writes them (compared
with its output), and the page plays the transition with the **View Transition
API** around the change of slide — leaving the slide that has it, and, going
back, coming to it — where the browser has the API, with a plain fade when the
viewer asks for reduced motion. Keyframes of a theme's own
(`marp-transition-NAME`) are found by name in the page's styles as marp-cli's
runtime finds them. A slide's `<style scoped>` may define them too: its keyframes
are renamed with the slide's key and so is the transition, as marp-cli does
(`foo` becomes `foo-KEY`, with no built-in to fall back on; in v0.7.0, compared with
marp-cli's output). The on-screen controller (previous, page, next, full screen) shows while
the pointer or a key moves and hides after 2.5 s. `--bespoke.progress`,
`--bespoke.osc=false`, `--bespoke.transition=false` and `--template bare` choose
what the page has. The page was driven in headless Chrome to check it.

### Transitions and fragments in the PDF, PPTX and ODP

The exports carry what the HTML plays. A slide's `transition` is written on
the **next** slide, which it comes in on (marp-cli plays a slide's directive when
leaving it), at the nearest effect the format has:

| format | where | exactly | approximately |
| --- | --- | --- | --- |
| PPTX | `p:transition` (ECMA-376 19.5) with `spd` | 8 of 33: `clockwise`, `diamond`, `fade`, `iris-in`, `pull`, `push`, `slide`, `wipe` | 25 |
| ODP | `smil:type`, `smil:subtype`, `smil:direction` on the page style, and the duration in the page's timing (OpenDocument 1.3 20.242-20.245, SMIL 2.0 12.8) | 11 of 33 | 22 |
| PDF | `/Trans` (ISO 32000-1 12.4.4.1, Table 162), with `/D` | 2 of 33: `fade`, `wipe` | 31 |

The mapping is one table, `export/animation.go`, and a test checks each entry
against what the format allows. A PDF's Push, Cover and Uncover move left to
right or top to bottom only, so Marp's right-to-left ones are approximate there.
A custom transition (a theme's or slide's own keyframes) is a fade. One warning
lists the substitutions of an export. Durations keep the nearest of PowerPoint's
three speeds (`spd`) and OpenDocument's page style; a PDF and an ODP's timing keep
the seconds. The transitions are not drawn by the pictures-only exports
(`--pptx-raster`'s slides have theirs too, as pictures). Marp's `backward`
keyframes, played going back, have no equivalent in any of them.

**Fragments** are builds in the editable decks (`--pptx`, `--odp`): one click for
each fragment, in order, that fades in the shapes of that item (its text, its
marker), written as PowerPoint's entrance effect Fade (`p:timing`) and as
OpenDocument's `ooo-entrance-fade-in` (`anim:par`, `anim:set`,
`anim:transitionFilter`). Which shapes are an item's is read from the layout: the
slide is laid out once for each step, with the later fragments hidden in place. A
deck with fragments takes that many more layouts to write (measured in
BENCHMARKS.md); one without is as fast as before. In the PDF they are pages only
with `--pdf-fragments`.

**Presenter view** (in v0.7.0). The `p` key, or the controller's last
button, opens marp-cli's presenter view in a window: the current slide, the
step after it, the speaker notes, the page, the time and a timer (click it to
reset; `+` and `-` size the notes; the bar between the slides and the notes
drags). Same URLs and sync as marp-cli's bespoke template, read from its
4.5.1 sources: `?view=presenter&sync=KEY` for the window, `?view=next` for the
frame that shows the next step (told by `postMessage`, `navigate:i,f`), and
the windows follow one another through `localStorage`, key
`bespoke-marp-sync-KEY`, `{index, fragmentIndex, reference}`, the other
window's `storage` event carrying a change — in both directions. It needs no
network and does not work where `localStorage` does not (the button says so).
The notes are in the page as `<div class="slides-note">` of the slides that
have some, one `<p>` for each comment, **escaped** (`&`, `<`, `>`: a note is
text, never markup) and hidden by `display: none`, so they are not in what the
audience's screen reader reads; the presenter view takes them. `--bare` has
none of it. The two views add about 15 KB to a page (a test keeps them under
15 500 bytes; marp-cli's bespoke.js is 25 KB alone).

**Overview view** (in v0.8.0). `o` or `Escape` — as in marp-cli, which
toggles with both — the controller's grid button, or the presenter view's page
counter shows every slide whole in a grid over the page. It is the page again in
a frame, `?view=overview&sync=KEY` (`&closeOnSelect=1` over the page, not over
the presenter view, where choosing a slide leaves it open). The arrows choose a
slide (up and down by row, `Home`, `End`) and the other windows follow through
the same `localStorage` state; `Enter`, `Space` or a click chooses a slide and,
over the page, closes the overview; the frame's "Close overview" button, `o` and
`Escape` close it. The slides are focusable and labelled (`role="button"`,
"Slide N"), the closed overview is `inert`, and no transition plays over it.
No network; it needs `localStorage`, like the presenter view. Driven in
headless Chrome over the page and over the presenter view.

**Configuration files.** marp-cli's `.marprc`, `.marprc.json`, `.marprc.yaml`,
`package.json` (the `marp` key) and the `--config-file` file are read when they
are JSON or YAML, from the working directory only (marp-cli's search does not
look in the parents; `marp.config.json` is only loaded by `--config-file`).
`marp.config.js` and the other JavaScript or TypeScript files are programs,
which `slides` does not run: it says so. Options that mean something here
(`title`, `theme`, `themeSet`, `html`, `inputDir`, `output`, `bespoke`,
`template`, `pdfOutlines` ...) are applied under the flags, and paths are
relative to the file; `engine`, `options` and `browser*` have no meaning
without Marp's engine and a browser and are ignored with a warning.

## Watch, serve, preview

`--watch`, `--server` and `--preview` are marp-cli's, with its routes, query
keys and live reload protocol (read from its 4.5.1 sources), and with the
security a local server needs:

- **`--server dir`** serves the directory: files as they are, decks converted
  per request (`?pdf`, `?pptx`, `?png`, `?jpg`, `?notes`; the PPTX comes as an
  attachment; a failing deck answers 503 with its message), `index.md` or
  `PITCHME.md` as a directory's page, else a listing with links to each deck's
  PDF and PPTX. Pages open a WebSocket to `/.__marp-cli-watch-notifier__/<id>`
  and reload when the deck, or anything under the directory, changes. At most a
  few decks are converted at once.
- **Bound to the loopback** (marp-cli listens on every interface). `--host`
  changes it and warns. The **Host** header must be a loopback name (or the
  host it listens on), which stops DNS rebinding; a WebSocket's **Origin** must
  be the server's own. Behind a reverse proxy, `--allowed-host
  slides.example.org` (repeatable) adds the proxy's public name to the
  accepted Hosts, and so to the accepted Origins. The checks stay on, and the
  server stays on the loopback. The
  [self-hosting guide](https://go-slides.github.io/docs/0.18/self-hosting/)
  puts it, and the playground, behind Caddy with HTTPS and an OpenID Connect
  sign-in. Cross-site subresource requests (`<script src>`,
  `fetch`) are refused by their `Sec-Fetch-*` headers. A path is cleaned,
  its symbolic links are resolved and the result must be inside the directory
  (`..` and a link out of it are refused, `?pdf` included); dotfiles
  (`.git`, `.env`) are never served; only GET and HEAD are answered.
- **`--watch`** builds again the deck that changes and, if a theme, kinds,
  data or configuration file changed, all of them; a deck that fails is
  reported and watched still. The pages it writes open a socket on a loopback
  port (37717 or the next free one) whose address holds the SHA-256 of the
  deck's path; the socket accepts the `null` origin of a file page and the
  loopback's, nothing else.
- **`--preview`** opens the default browser (`open`, `xdg-open`,
  `rundll32`) on the server, or on the HTML pages just built (the first only
  when there are more than three decks). There is no window of its own: unlike
  marp-cli's, which drives Chrome, `slides` has none to drive.

## Images and PDF without a browser

Marp CLI drives a headless Chrome for its PDF and image output. `slides` uses
the go-* libraries instead:

- [go-webengine](https://github.com/go-webengine/engine) lays out and paints
  each slide. The slides go through the box frame (`deck.FrameBox`), which
  needs neither `<foreignObject>` nor generated content: the theme's
  `section::after` is lowered to a real element carrying its evaluated content.
- [go-pdfkit](https://github.com/go-pdfkit/pdfkit) writes the PDF: one page
  per slide at the slide's size, and an outline of the slides and their
  headings. The pages are **vectors**: go-webengine draws the laid-out slide
  through its `pdfcanvas` instead of into pixels, so the text is text in the
  fonts it was laid out with (subset-embedded, selectable, searchable),
  backgrounds, borders and gradients are paths and shadings, an image used
  on many slides is embedded once, and links are clickable. An element with
  no vector form here (`opacity`, a `filter`, a blurred shadow, a fading
  gradient) is drawn as a bitmap of that element only, its text kept
  selectable over it. Formulas, emoji and SVG images are **vectors** too: each
  distinct drawing is one form XObject, painted wherever it is used. A formula
  is tagged as a Formula whose `/Alt` and `/ActualText` hold its TeX. Its glyphs
  are outlines, so poppler and mupdf do not extract that text, but a reader of
  the structure does. `--pdf-raster` writes one image per page instead.
- The fonts the built-in themes ask for (Lato, Roboto Mono) come from
  [go-opentype/fonts](https://github.com/go-opentype/fonts), embedded, so no
  render touches the network.
- **Tagged, accessible PDF** (after v0.9.0): the vector PDF carries its
  logical structure, which screen readers read in order:
  - each slide is a `Sect`, holding its headings, paragraphs, lists (with
    their labels), tables (header cells with their scope), links and
    images with their alt text;
  - each formula is a `Formula` whose description is its TeX source;
  - code stays text, without its line numbers or callout discs;
  - backgrounds, page numbers and decorations are artifacts, which a reader
    skips;
  - speaker notes (`--pdf-notes`) are annotations in the structure.

  The file declares PDF/UA-1, with the deck's `title` and `lang` (`--lang`,
  else `en`), and the viewer shows the title. It passes veraPDF's PDF/UA-1
  profile, unless the deck itself starts below `#` or skips a heading level,
  as `#` then `###` does: PDF/UA forbids both, and only the deck's author can
  fix them. Chrome's
  PDF of the same deck (marp-cli) is tagged too, but fails seven of
  PDF/UA's rules, and has no section per slide and no formula. Tagging the
  100-slide benchmark deck costs 4% in size (788 against 757 KiB) and nothing
  measurable in time (379 against 375 ms). `--pdf-tags=false` writes the PDF
  without tags.

- `--image-scale 2` renders at two device pixels per CSS pixel (2560×1440 for
  16:9). Text and vectors are drawn at that density, not enlarged.
- Local images are refused unless `--allow-local-files` is given, as with
  marp-cli. Even then, only files under the deck's directory are read: a deck
  from elsewhere cannot reach `~/.ssh`.

Several and split backgrounds (`![bg left:40%]`) render as Marp's layers do.

Slides render four at a time and are written as they come, so a long deck is
never held in memory as images. Against marp-cli 4.5.1 on the same machine, a
100-slide deck exports to PNG in 0.77 s against 5.2 s and to PDF in 0.26 s
against 1.5 s, in a seventh of the memory; the PDF is 792 KiB against
marp-cli's 836 KiB (10 MiB when its pages were images). See [BENCHMARKS.md](BENCHMARKS.md).

On several cores (wall time in ms, `slidesbench -cores 1,2,4,all`, M4 Max,
marp-cli 4.5.1, whose time does not depend on the cores):

| Deck, mode | go-slides, 1 core | 2 | 4 | 16 | marp-cli |
| --- | ---: | ---: | ---: | ---: | ---: |
| 100 slides, PNG | 2,628 | 1,397 | 899 | **766** | 5,197 |
| 100 slides, PDF | 544 | 331 | 247 | **256** | 1,534 |
| 100 slides, PPTX | 692 | 435 | 317 | **276** | 7,248 |
| gaia 20, PNG | 731 | 394 | 227 | **222** | 2,331 |
| gaia 20, PDF | 85 | 64 | 57 | **58** | 1,411 |
| math and code 20, PPTX | 395 | 268 | 189 | **179** | 2,527 |

go-slides is faster than marp-cli on every deck and mode measured, on one
core as on sixteen. The slides, and the decks of a multi-file build, are
scheduled by go-filesystems/inflight's `Ordered`: bounded, output in order.
From v0.18.0 to v0.26.0 the 100-slide PDF and PPTX took about 2.6 s and
2 GiB, because the engine rebuilt a variable font's instances for every page.
With go-webengine/engine v0.48.0 they take 0.26–0.28 s and under 200 MiB
([#117](https://github.com/go-slides/slides/issues/117), see
[BENCHMARKS.md](BENCHMARKS.md#cores)).

Lato (Regular, Bold, Black) and Roboto Mono (Regular, Bold) are embedded
upright and italic, so gaia's headings, code and emphasis render with their
own faces. Each face is parsed the first time a slide draws it, so a deck in
the default theme loads none of them. Built with the `slides_fontsext` tag,
the exports embed none of these fonts. The host then serves `export.FontNames()`
(the bytes are `export.FontData` in a normal build) and passes them in with
`export.SetFontSource`. go-slides' playground does this, together with
go-webengine's `webengine_fontsext`: its browser worker fetches only the faces
a deck draws.

## Math and code

- **Math**: `$…$` inline and `$$…$$` display, with Marp Core's delimiter
  rules (a `$` followed by a space does not open, one followed by a digit does
  not close). Formulas are typeset by
  [go-tex/math](https://github.com/go-tex/math) (STIX Two Math) into inline
  SVG sized in `em`, so they follow the text's size and sit on its baseline,
  in the HTML as in images and PDF. A formula that does not parse stays visible
  as written. The font is a `mathfont.Provider`, loaded on demand: see
  [Math font on demand](#math-font-on-demand).
- **Code**: fenced blocks are coloured by
  [go-rouge](https://github.com/go-rouge/rouge) in highlight.js class names,
  which is what Marp's themes style. A language go-rouge does not know is
  written as plain text, as Marp Core does.
- **Line numbers** (in v0.8.0), optional, which Marp Core does not have
  (marp-core 4.4.0 has no line numbering; it ignores what follows a fence's
  language, so a deck that uses the syntax renders in Marp as without it).
  Per block, in braces after the language: ` ```go {lineNumbers} `, `{lineNumbers=10}`
  to start at 10, `{lineNumbers=false}` to turn it off. Slidev's `{lines:true}` and
  `startLine=`, Pandoc's `{.numberLines startFrom="10"}` are read too. For a
  slide and the slides after it — and so for a kind — the `lineNumbers`
  directive: `<!-- lineNumbers: true -->` (`_lineNumbers` for one slide). The
  numbers start each line inside the theme's code box, set apart by a rule.
  Each sits on its line's baseline even when a line is taller (a callout, an
  emoji). They are muted by a colour mixed from the code's colour and its
  background (4.5:1 contrast or more in default, gaia and uncover, light and
  dark), **not selectable** in the HTML page, and hidden from screen readers.
  In a PDF they are drawn but left out of the text, so `pdftotext` reads the
  code alone. In a PPTX or ODP they are editable text at the start of each line.
  Without the option a page is as before, to the byte.
- **Code callouts** (in v0.8.0): a numbered disc at the end of a code line
  that refers to a note below the block. The syntax is
  [Quarto's](https://quarto.org/docs/authoring/code-annotation.html), which is
  also Asciidoctor's comment form. The marker is a comment of the code's own
  language, and the notes are the ordered list right after the block:

  ````markdown
  ```go
  func main() { // <1>
      x := load() // <2>
  }
  ```

  1. The entry point.
  2. Reads the input.
  ````

  Recognised comments: `//`, `#`, `--`, `;`, `;;`, `%`, `'`, and the wrapped
  `<!-- <1> -->` and `/* <1> */`. Several markers can end a line (`// <1> <2>`).
  A marker after a comment's own text keeps the text (`x = 1 # count <1>`).
  The markers become discs only when the list starts at 1 and has an item for
  every number; otherwise the block stays as written. The discs are rings in
  the code's colour (default, gaia and uncover, light and dark). They are not
  selectable: copying the code gives the code without its markers. In a PDF they
  are vectors left out of the text; in a PPTX or ODP they are editable shapes.
  The option combines with line numbers. Marp Core has no callouts (marp-core
  4.4.0), so in Marp the comments and the numbered list show as written. A deck
  without callouts renders as before, to the byte.

  In v0.9.0, in the HTML page, hovering a disc or giving it the keyboard's
  focus (Tab) tints its note, and a note does the same for its disc, as
  Quarto's `code-annotations: hover` does. The style sheet does this alone
  (`:has()`), with no script, so it works the same in the playground's
  sandboxed preview and in VS Code's. Each disc is described by its note
  (`aria-describedby`), so a screen reader reads the note at the disc. The
  tint only fades in when the reader has not asked for reduced motion. Images,
  PDF, PPTX and ODP are byte for byte as before.

### Math font on demand

The font go-tex/math typesets with, STIX Two Math (838,508 bytes, 643,844
gzipped), sits behind a `mathfont.Provider` (package `mathfont`): one method,
`Font() ([]byte, error)`. `mathfont/embedded`, go-tex/math's own copy, is the
one the module ships and the `slides` command links, so the default build writes
the same bytes as before. A host that must not link it (the playground's
WebAssembly module, which would fetch the font when a deck has a formula) builds
with the tag `slides_nomathfont` and registers a provider of its own with
`mathfont.Register`, now or later. go-tex/math needs no change: `math.New`
already takes the font's bytes, and with nothing calling `math.DefaultFont` the
linker leaves the font out of the module. Measured on 2026-11-15 with
`GOOS=js GOARCH=wasm go build ./internal/wasmprobe`, gzip -9: 10,273,795 bytes
become 9,619,232 (7,994,937 become 7,339,723 with `slides_novideo`), 655 KB
less. go-tex/math's code (248 KB raw) stays: it is the typesetter.

**The font is untrusted input, and bounded.** `mathfont` refuses a font over 8
MiB, without an OpenType signature, or one that panics the parser. go-opentype
v0.23.0 checks every count a font declares against the bytes present (cmap,
CFF2, GSUB/GPOS, MATH, the variation tables), decodes a shared sub-table once,
and gives each glyph a budget (a composite at most 65,535 points, a CFF
charstring at most 131,072 operators and 65,536 points): a font of a few hundred
bytes that declares gigabytes is an error, and a glyph that expands into millions
of points is not drawn (go-opentype/opentype#75, go-slides/slides#111). What
go-opentype cannot bound is the sum over glyphs, because go-tex/math keeps the
path of every glyph and size it typesets, so `mathfont` bounds that itself,
before parsing: a TrueType font is refused when loading its glyphs would
allocate over 128 MiB (8 times the largest system font measured), a CFF font,
the shipped STIX font's kind, when reading its glyphs would run over 1,350,000
charstring operators in all (go-opentype's own cost, `GlyphSVGPathCost`, subroutines
included; STIX Two Math is 166,885, a margin of 8) or keep over 64 MiB of path
text (STIX Two Math keeps 8.2 MB, a margin of 8). The work bound counts
operators, not seconds: the same font is accepted or refused on every host, and
refusing a font made of glyphs that run and draw nothing takes a few
milliseconds. It also drops the tables go-tex/math never reads (GSUB, GPOS,
GDEF, kern, the variation tables). Refusing a hostile font costs no more memory
than one glyph; a font that passes is bounded in memory and in work. The bombs
are tests (`mathfont/bomb_test.go`), under a small allocation ceiling. These are
the bounds of go-opentype v0.25.0 and go-tex/math v0.50.0; a font from a source
you trust is still the safer choice.

**Before the font arrives.** Rendering is synchronous and never waits. With no
provider, or one whose `Font` returns an error because the bytes are not there
yet, a formula is not typeset: it stays its TeX source, in
`<span class="math-error" title="mathfont: the math font is not available: ...">`
(the way a formula that does not parse is written), with no warning and no
failure. When the font has arrived, register the provider again and render the
deck again: the formulas are typeset on that render. A `Font` error is not
remembered, so a provider that loads on first use needs no other call. A
`deck.RenderCache` renders again the slides that kept a formula as source once a
provider is registered.

A provider and its bytes are untrusted. The font is refused unless it is at
most 8 MiB and starts with an OpenType, TrueType or collection signature; a font
go-tex/math cannot read is an error, remembered (it is not parsed again) until
the next `Register`; a panic in the provider, or while typesetting with its
font, is an error. The font is parsed once per `Register`.

## PowerPoint and OpenDocument

`--pptx` writes the deck through
[go-ooxml](https://github.com/go-ooxml/ooxml)'s `WritePresentation`, and
`--odp` through [go-odf](https://github.com/go-odf/odf)'s, with the speaker
notes and the deck's title, author, description and keywords.

The slides are **editable** — marp-cli's PPTX is one picture a slide. Each
slide is drawn from its layout, the one the PNG and PDF exports draw, by
go-webengine's `officecanvas`: one text box per line of text, in the fonts
the slide was laid out with (embedded in the file, so the slide looks the
same on a machine without Lato or Inter), with bold, italic, colours, letter
spacing and links; backgrounds, borders and rounded boxes as shapes;
gradients as gradient fills (as pictures in the ODP, whose gradients have two
colours); pictures stored once however many slides show them, shrunk to the
size they are drawn at (never enlarged) and encoded as JPEG at quality 85 when
opaque (PNG when that is smaller, or when they have transparency), so a
3072x4096 photograph used as a background is under 1 MB in the file, not 38 MB. A formula, an
emoji or an SVG image is a **group of vector shapes** (`p:grpSp`, `draw:g`),
which you can move and resize as one, sharp at any zoom. Some things a slide
cannot express, and those become a picture of that element, its text kept
over it:

- an element under `opacity`;
- a `filter`;
- a blurred shadow;
- an SVG that needs a clip or a radial gradient. Rendered back
by LibreOffice, a slide is within 0.04–2 % of the PNG export's pixels
(`go run ./internal/cmd/officecheck`).

`--pptx-raster` and `--odp-raster` write one picture a slide instead, as
before. Pictures render at scale 2 unless `--image-scale` says otherwise.

## Fitting headings

`# <!-- fit --> Title` scales the heading so its one line fills the slide's
width, up or down, as Marp Core does. The HTML page runs a small script in
the browser. It measures the heading's natural width and scales the font size
by the ratio. The image, PDF, PPTX and ODP exports do the same in Go, through
go-webengine's `Engine.Adjust`, so no export runs JavaScript. The native fit
reads the same geometry and computes the same lengths as the script.
`TestFitHeadingsMatchFitScript` checks that the two give the same pixels, and
exports made the old way are byte-identical. Only slides with a fitting
heading are laid out twice.

## Emoji

Emoji shortcodes (`:smile:`, `:+1:`, `:heart_eyes:`: markdown-it-emoji's 1,903
names, which are the ones Marp Core knows) and Unicode emoji (😄, 👩‍💻, 🇫🇷, 1️⃣)
become [Twemoji](https://github.com/jdecked/twemoji) images, exactly as Marp
Core writes them:

```html
<img class="emoji" draggable="false" alt="😄" src="data:image/svg+xml;base64,…" data-marp-twemoji=""/>
```

Marp Core's `src` is a CDN URL, which a deck shown offline, printed or turned
into a PDF cannot fetch; here it is a `data:` URI of the SVG, taken from the
embedded set of [go-icons/twemoji](https://github.com/go-icons/twemoji) (2 MB
compressed, read lazily: a deck without emoji pays nothing). The rule that
sizes the image (`img[data-marp-twemoji]`, one `em`) is added to the theme as
Marp Core adds it. HTML, images, PDF, PPTX and ODP all draw them, as vector
shapes in the PDF and the editable decks. The SVG is drawn by go-webengine
through
[go-gfx/oksvg](https://github.com/go-gfx/oksvg), the fleet's fork of oksvg with
`clipPath` and correct multi-set arc commands: all 4,009 graphics are drawn, and
the ones that srwiley/oksvg got wrong (🪇, about 200 in all) match Chrome.

The rules are Marp Core's, pinned by `testdata/oracle/emoji.md`:

- Shortcodes are recognized in text, not in code; Unicode emoji are also
  converted inside code spans and blocks, as Marp Core does.
- Text-default characters (`©` `™` `✔` `▶`) stay text unless followed by
  U+FE0F (`✔️`); `❤` is the exception. A U+FE0E after an emoji keeps it text.
- A heading's `id` and outline use the emoji a shortcode stands for.
- `--no-emoji` (`Config.NoEmoji`, Marp Core's `emoji: false`) leaves all of it
  as text.

Where it differs, it converts more: `✌️ ☝️ ✍️ 🏋️` and a few other text-default
characters that Marp Core's emoji-regex leaves as text. See the
[twemoji README](https://github.com/go-icons/twemoji#reading-text-the-way-marp-core-does).

**Attribution.** The graphics are Twemoji, Copyright 2020 Twitter, Inc and other
contributors, licensed [CC-BY 4.0](https://creativecommons.org/licenses/by/4.0/),
continued by the [jdecked/twemoji](https://github.com/jdecked/twemoji) project.
Decks that show them should credit them.

### Emoji data on demand

The graphics (2 MB gzipped, which barely compresses) sit behind an
`emoji.Provider` (package `emoji`): one method, `SVGByStem(stem)`, asked once
for each graphic a deck uses. `emoji/embedded`, go-icons/twemoji's set, is the
one the module ships and the `slides` command links, so the default build writes
the same bytes as before. A host that must not link it (the playground's
WebAssembly module, which would fetch the data when a deck needs it) builds with
the tag `slides_noemoji` and registers a provider of its own with
`emoji.Register`, now or later; `emoji.Stems()` lists the 4,009 stems it may be
asked for. Measured on 2026-11-15 with `GOOS=js GOARCH=wasm go build
./internal/wasmprobe`, gzip -9, on main with the math font (v0.22.0):
10,273,795 bytes become 8,210,729, 2.06 MB less (8,012,854 become 5,939,008
with `slides_novideo`).

What stays in the binary is everything that recognizes an emoji, so that reading
a text never calls a provider: the list of stems (69 KB), the 1,903 shortcode
names (35 KB), the list of text-default characters (1 KB) and `emoji.Cut`
(which allocates nothing). A heading's `id` and outline still read a shortcode
as the emoji it stands for, with or without a provider.

**Before the data arrives.** Rendering is synchronous and never waits. With no
provider, or one that answers "none" because its data is not loaded, an emoji
stays the text that was written (the Unicode character, or `:smile:` with its
colons), with no warning. When the data has arrived, register the provider again
and render the deck again: the images appear on that render. A provider must
answer the same way for the same stem while it is registered. A
`deck.RenderCache` renders again the slides that kept an emoji as text once a
provider is registered.

A provider is untrusted. An SVG is at most 256 KiB and must start with `<svg` or
`<?xml`, a panic counts as "none" (contained once for each graphic, not for each
character), and at most 8,192 images (16 MiB) are kept between renders; an
answer out of bounds is "none".

## Terminal recordings

An [asciinema](https://asciinema.org) recording is an image whose file ends in
`.cast` (asciicast v2 and v3):

```markdown
![cast](demo.cast)
![A build, at the failure](demo.cast#t=12.5)
```

The alternative text names the recording for screen readers (`cast` alone
means the recording's title). `#t=12.5` (or `#t=1:23`) picks the moment the
static outputs show; without it that is the end of the recording. The file is
read from the deck's folder (a URL, an absolute path or a `..` is refused).

- **HTML** (the page, and the playground's preview): the recording replays in
  a small player of ours, embedded in the page. It has play and pause, a
  speed button and a position bar. It fetches nothing, evaluates nothing and
  loads no third-party script: the recording is replayed to frames in Go and
  the page carries them as data (`<script type="application/json">`) that the
  player turns into text nodes and CSS properties, never markup. It plays once
  when it first comes on screen, and starts paused, showing its poster, when
  the browser asks for reduced motion (`prefers-reduced-motion`). Its buttons
  do not turn the slide.
- **PDF, PPTX and ODP:** the terminal at the moment `#t=` names, as vector
  text in the theme's monospace font (the 16, 256 and direct colours, bold,
  italic, underline, strike-through and inverse; backgrounds as shapes), text
  that can be selected and searched. Never a bitmap. Bold and italic are drawn
  where the theme's monospace font has such a face (Roboto Mono in `gaia`);
  the engine's own fallback monospace face, which the default and `uncover`
  themes end on, has only a regular one.

The emulator (`github.com/go-widgets/vt`) reads the control sequences of ECMA-48 clause 5.4
and the xterm subset a screen needs; it answers nothing and the title, clipboard
and similar strings are dropped. A recording is untrusted input and is
bounded (`internal/cast.DefaultLimits`): the file 16 MiB, a line 1 MiB, 500,000
events, 3 hours after the idle time limit, a terminal of 400 by 200 cells, the
work of the emulator (a billion cell updates, so that a few bytes of
`CSI 65535 S` cannot ask for much) and the frames 6 MiB (the player's frames
are made coarser, then the recording is refused). A recording over a bound or
not well formed is refused with a coded error (`cast.limit`, `cast.syntax`,
`cast.version`, `cast.path`): the build goes on, the slide shows a note in its
place, and the problem is a warning with that code. The parser and the emulator
are fuzzed (`go test -fuzz FuzzParse ./internal/cast`, `-fuzz FuzzWrite`
in the go-widgets/vt repository) with their corpus in `testdata/fuzz`.

## Video

An image whose file ends in `.mp4`, `.m4v` or `.webm` is a video:

```markdown
![video](clip.mp4)
![The demo loop muted](clip.mp4#t=12.5)
![video](https://example.com/talk.webm)
```

`#t=12.5` (or `#t=1:23`) picks the **poster**: the picture shown before playback
and in the static outputs, the first one by default. `autoplay`, `loop` and
`muted` in the alternative text are go-slides' own keywords, written like Marp's
image keywords (Marp has none for video that were checked); `autoplay` is
honoured only with `muted`, otherwise it is ignored with a warning. The other
words are the accessible label.

| Output | What the video becomes |
| --- | --- |
| HTML (CLI, playground) | `<video controls playsinline preload="metadata">` with the poster as a data URI. Never starts with sound; under `prefers-reduced-motion` autoplay and loop are taken off and the video is paused; an autoplaying (muted) video plays only while half visible. |
| PDF | the poster picture with a link to the file (the path as written, or the URL). No RichMedia: that plays only in Acrobat, so playback is by following the link. |
| PPTX | the file as a media part (`a:videoFile` and `p14:media`) behind the poster picture. Keynote: imports as a movie and plays (verified). LibreOffice Impress: imports PPTX and ODP as a video and decodes it (verified). PowerPoint: not yet verified. |
| ODP | the file under `Video/` as a `draw:plugin` (ODF 1.3 Part 3, 10.4.8) before the poster `draw:image`. |

A URL is streamed by the HTML page and linked by the others; nothing is fetched
at build time, so nothing is embedded in PPTX or ODP, and the poster is a card.

| Container | Codec | Poster | HTML | PPTX / ODP |
| --- | --- | --- | --- | --- |
| MP4, WebM / Matroska | H.264 (`avc1`, `avc3`) | decoded, in pure Go (go-avkit/decode, no ffmpeg) | plays | embedded |
| MP4, WebM / Matroska | H.265, VP8, VP9, AV1, others | neutral card, warning `video.codec` | plays where the browser decodes it | embedded |

The file is untrusted and bounded (`video.DefaultLimits`): 64 MiB, 262,144
boxes or elements nested at most 16 deep, a frame of at most 4096x4096, and a
poster decoded from at most 600 samples after the keyframe before it (8 MiB a
sample). A refusal is a coded error, `video.limit`, `video.syntax`, `video.codec`
or `video.path` (a path that is absolute, leaves the deck's folder or is not
http(s)): the slide shows `[video not shown: ...]` and the build warns. The
reader is fuzzed (`go test -fuzz FuzzOpen ./video/avkit`). In the playground a
video added to a project stays in the browser.

The container reader and the poster decoder sit behind a `video.Provider`
(package `video`); `video/avkit`, go-avkit's, is the one the module ships and
the `slides` command links. A host that must not link go-avkit (the
playground's WebAssembly module runs it in a worker, on demand) builds with the
tag `slides_novideo` and registers a provider of its own with `video.Register`;
the limits above are checked by `video.Open` before any provider is asked, and
a build with no provider refuses a video with `video.unavailable`.

## Animated SVG

An SVG image that animates itself (`![](spinner.svg)`) plays in the HTML page,
where the browser runs its SMIL and CSS animations. The exports carry it too
(`export/svganim.go`, the model of [go-gfx/oksvg](https://github.com/go-gfx/oksvg)'s
`svganim` package):

- **PPTX and ODP**: each animated element is a shape of its own, and its
  animations start with the slide, as PowerPoint's `p:animMotion`, `p:animRot`,
  `p:animScale`, `p:anim` (a time-value list) and `p:animClr`, and as
  OpenDocument's `anim:animateMotion`, `anim:animateTransform`, `anim:animate`
  and `anim:animateColor`. The element's net movement is sampled at the
  animation's own times and split into the movement of its centre, a rotation
  and a scale about it, so easing, several keyframes and a rotation about
  another point are exact, not approximated by the end values.
- **Frames**, when native cannot say it: the whole image is rendered at the
  animation's own times (12 frames a second, at most 240 frames, 16 million
  pixels in all) and embedded as an animated GIF, which PowerPoint and Impress
  play. Which path an image took is one warning line: `svg-animation: spin.svg
  (slide 1): animated natively in PPTX: 4 elements (rotate, opacity, ...)`, or
  `animated as frames ... because ...`. A picture is never left still without
  saying so.
- **PDF, PNG and JPEG** cannot animate: the drawing is the state at t=0, and one
  warning per export names the animated images. No JavaScript or RichMedia is
  embedded.

| Feature (SMIL `animate*`, `set`, or CSS `@keyframes`) | HTML | PPTX | ODP | PDF, images |
|---|---|---|---|---|
| translate, `animateMotion` (path, `mpath`, `rotate="auto"`) | plays | native | native | initial state |
| rotate, scale, about any point | plays | native | native | initial state |
| `r` of a circle, `width` and `height` of a rectangle (no stroke, no `rx`) | plays | native (scale) | native (scale) | initial state |
| `opacity` of a one-shape element | plays | native | native | initial state |
| `fill` or `stroke` from one colour to another, on a one-shape element | plays | native | native | initial state |
| `repeatCount` (`indefinite` too), `begin`, `dur`, `fill="freeze"`, CSS `animation-delay`, `animation-iteration-count`, `alternate` | plays | native | native | initial state |
| `calcMode` linear, spline, `keyTimes`, `keySplines`, CSS timing functions | plays | native (sampled) | native (sampled) | initial state |
| `calcMode="discrete"`, CSS `steps()` on a transform | plays | frames | frames | initial state |
| path morphing (`d`), `stroke-dashoffset`, `x`, `y`, `cx`, gradients | plays | frames | frames | initial state |
| skew, reflection, several clocks on one element, nested animated elements | plays | frames | frames | initial state |
| `begin="click"` and other events | plays | not carried (warning) | not carried (warning) | initial state |
| animated `<img>` of a drawing with a clip or radial gradient | plays | frames | frames | initial state |

A local image is read only with `--allow-local-files` (the deck's own
directory), as in marp-cli; without it the export no longer drops it silently:
`local-file-blocked: "spinner.svg" (slide 2) is a local file, blocked by security
reason ... Use the --allow-local-files option`, or `local-file-missing`.

Every read is bounded (`svganim.Limits`: 8 MiB of SVG, 50,000 elements, 2,000
animations, 256 keyframes, 60 s, 240 frames); the parser is fuzzed
(`go test -fuzz FuzzParse ./svganim` in oksvg). Checked: LibreOffice Impress
(macOS) re-saves the ODP and the PPTX keeping every animation node, and
re-exports the ODP as PPTX; Keynote (macOS) imports the shapes and the GIF
(its animations were not inspected); PowerPoint: not yet verified.

## Examples

[`examples/`](examples) holds twelve small decks, each showing one thing well:
the three themes, kinds (with a kinds file), Go templates, an HCL front matter,
math, images and backgrounds, code with line numbers and callouts, emoji and
fitting headings, transitions and speaker notes, and a complete short talk.
CI builds each of them to HTML and PDF. The documentation has a
[gallery](https://go-slides.github.io/docs/latest/gallery/) of them with an
"Open in the playground" link, and the
[playground](https://go-slides.github.io/playground/) offers the single-file
ones in its Example menu.

## Packages

| | |
|---|---|
| [`deck`](deck) | parses a deck: directives, kinds, images, notes; renders slides |
| [`interp`](interp) | the template stage |
| [`theme`](theme) | Marp themes and the Marpit theme pipeline |
| [`viewer`](viewer) | the HTML page |
| [`export`](export) | images, PDF, PPTX and ODP, through go-webengine, go-pdfkit, go-ooxml and go-odf, from a `doc.Doc` |
| [`doc`](doc) | a built deck as the exports need it: each slide's HTML, the theme's style sheet and size, headings, notes, metadata; plain data, JSON-ready (in v0.13.0) |
| [`slides`](slides.go) | wires them together; `Build.Doc` makes the `doc.Doc` |
| [`project`](project) | the configuration a deck is built with: built-ins, `slides.hcl`/`slides.yaml`, then the flags (in v0.6.0) |
| [`vfs`](vfs) | the files a build reads: the disk, or a map an editor hands over, which reports what it lacked (in v0.6.0) |
| [`editor`](editor) | for editors, as data: the preview, problems positioned on lines, completion and hover (in v0.6.0); the deck's elements and images (`Result.Elements`, `Result.Images`) and `editor.Plan`, a gesture as text edits (in v0.32.0) |
| [`edit`](edit) | a gesture on the preview as a list of text edits of the deck file: `Plan`, `Apply`, `Inverse`; resizing an image through its `w:`/`h:` words (in v0.32.0) |

Since v0.13.0 the exports take a `*doc.Doc` (`b.Doc()` of a `*slides.Build`),
and `export` imports none of the renderer (goldmark, rouge, hcl, the
templates, the themes). A host can render a deck in one place and export it
in another. go-slides' playground renders in its preview worker and exports
in a worker that carries only the layout engine and the writers.

The [VS Code extension](https://github.com/go-slides/vscode) runs `editor`
compiled to WebAssembly: decks preview in VS Code's Markdown preview, on
vscode.dev too, with problems, completion and export through `slides`.
In v0.8.0, `editor` keeps each open deck's rendered slides and, after an
edit, re-renders only the slides whose source or inherited state (directives,
page number, total, heading ids, link references, source lines) changed
(`deck.RenderCache`, `Config.RenderCache`): the output is the same as a full
render, byte for byte. A slide that fell back for lack of a provider (a formula
left as TeX source without the math font, an emoji left as text without its
picture) is rendered again after the next `mathfont.Register` or
`emoji.Register`; the slides without a formula or an emoji stay cached, so a
host that registers a provider late needs no cache flush of its own.

### Editing the preview (v0.32.0)

`editor.Render` also returns `Elements` (each top-level block of the deck with
a stable id such as `s1.b0`, its byte span in the source and whether it is
locked, that is templated) and `Images` (each inline image of an unlocked
element, id `s1.b0.i0`, the span of its alternative text, the `w:`/`h:` size
the renderer reads, and `Background` for a `bg` image). Both are lists, never
`null`. An element's `Kind` is one of `heading`, `paragraph`, `list`, `code`,
`quote`, `html`, `table`, `math`, `other`. Offsets are bytes in the Go API; for
a JavaScript host the JSON also carries the same offsets in UTF-16 code units
(`spanUtf16` of an element, `altUtf16` of an image, `startUtf16` and `endUtf16`
of an edit). `Result.Digest` identifies what the ids were read from: the layout the deck
parses to (so a template that reads `env` or `now` and adds a block makes the
gesture `stale`), the source, its path and the request's project files and
directory listings (`Lang` and `HTML` do not shift ids). `edit.Inverse` carries UTF-16 offsets for the edited text.

`editor.Plan(req, editor.Gesture{Op: "resize", ID: "s1.b0.i0", Digest: r.Digest, Width: &editor.Size{Value: 320}})`
returns `PlanResult{Edits, Error, Code, Diagnostics}`: the `TextEdit`s that
write the size into the image's `w:`/`h:` words, touching nothing else. A host
applies them with `edit.Apply` (one gesture, one undo step; `edit.Inverse`
gives the way back), and renders again. Nothing is written that the renderer
would ignore: a percentage is accepted for a background image only, an inline
image gets code `unsupported`, as in Marpit. Other codes: `bad-request`,
`no-target`, `bad-size`, `locked`, `unsafe`, `stale` (the gesture's `Digest` is
not that of the request's source: render again), `parse`. The messages are
fixed texts, never what a parser or a template said. The check of a plan parses
the element with templates off and no file access. A plan for a label of
plain words allocates 9 times, against 2149 before v0.32.0.

## License

BSD-3-Clause. The built-in themes in [`theme/marp`](theme/marp) are Marp
Core's, under its MIT license ([`theme/marp/LICENSE`](theme/marp/LICENSE)).
The emoji graphics are Twemoji, CC-BY 4.0 (see [Emoji](#emoji)).

HCL support links [hashicorp/hcl/v2](https://github.com/hashicorp/hcl)
(MPL-2.0, used unmodified as a library) and
[zclconf/go-cty](https://github.com/zclconf/go-cty) (MIT).
