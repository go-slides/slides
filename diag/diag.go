// Package diag gives the errors go-slides returns a stable Code, at the place
// they are made: a deck that names an unknown kind, a template that does not
// parse, a YAML front matter that is not well formed. The message stays the
// compiler's or the parser's, in English; the Code is what a UI explains in its
// own language, and it survives a rewording of the message.
//
// A coded error is an ordinary error: Wrap keeps the text of the error it wraps
// (so the positions in it, "deck.md:12:5: …", still read the same) and
// errors.Unwrap reaches it. CodeOf finds the code anywhere in an error's chain,
// or in the branches of an errors.Join.
package diag

import (
	"errors"
	"fmt"
	"strings"
)

// Error is an error with a Code.
type Error struct {
	Code string
	// Err is the error this one names; its text is this error's.
	Err error
}

func (e *Error) Error() string { return e.Err.Error() }
func (e *Error) Unwrap() error { return e.Err }

// Wrap is err with the code; nil stays nil, and an error that has a code
// already keeps the inner one (the cause names the problem, not the layers).
func Wrap(code string, err error) error {
	if err == nil {
		return nil
	}
	if CodeOf(err) != "" {
		return err
	}
	return &Error{Code: code, Err: err}
}

// Errorf is a new coded error, its text format filled with args (a %w in it
// wraps as fmt.Errorf does).
func Errorf(code, format string, args ...any) error {
	return &Error{Code: code, Err: fmt.Errorf(format, args...)}
}

// CodeOf is the code of err's first coded error, "" when there is none.
func CodeOf(err error) string {
	var e *Error
	if errors.As(err, &e) {
		return e.Code
	}
	return ""
}

// Leaves are the errors an error is joined of, each with its own code: an
// errors.Join (or a fmt.Errorf with several %w) is split, anything else is one.
func Leaves(err error) []error {
	if err == nil {
		return nil
	}
	if j, ok := err.(interface{ Unwrap() []error }); ok {
		var out []error
		for _, e := range j.Unwrap() {
			out = append(out, Leaves(e)...)
		}
		return out
	}
	return []error{err}
}

// Codes are the codes, with what each means in English: the text a UI
// translates (its catalogue has a message for each code).
var Codes = map[string]string{
	"kind.unknown":      "The slide names a kind that is not defined.",
	"directive.unknown": "The directive is not one go-slides knows.",
	"template.function": "The template calls a function that does not exist.",
	"template.exec":     "The template failed while it was filled in.",
	"template.syntax":   "The template is not well formed ({{ … }} unbalanced or unexpected).",
	"yaml.syntax":       "The YAML is not well formed.",
	"hcl.syntax":        "The HCL is not well formed.",
	"hcl.unsupported":   "The HCL file uses something go-slides does not read.",
	"theme.unknown":     "The deck's theme is not one that exists.",
	"file.missing":      "A file the deck reads cannot be found.",
	"include.cycle":     "A file includes itself, directly or through other files.",
	"include.limit":     "The includes are nested too deep, too many, or too large.",
	"template.limit":    "The template would write, repeat or step through more than go-slides allows.",
	"deck.limit":        "The deck nests blocks (quotes, lists) deeper than go-slides allows.",
	"kind.cycle":        "A kind extends itself, directly or through other kinds, or its chain is too long.",
	"theme.archive":     "The theme package is not a safe tar.xz archive (unsafe path, link or special file, duplicate name, GNU or sparse extension, or a damaged xz stream).",
	"theme.limit":       "The theme package is larger, has more files or compresses better than go-slides allows.",
	"theme.meta":        "The theme package's theme.hcl is missing, not well formed or invalid.",
	"theme.css":         "A CSS file of the theme package imports or loads something from outside the package.",
	"theme.svg":         "An SVG of the theme package has a script, an event handler or an external reference.",
	"theme.font":        "A font of the theme package is not a font, or is too large.",
	"theme.checksum":    "A file of the theme package does not match its declared sha256.",
	"theme.version":     "The theme package needs a newer go-slides.",
	"cast.syntax":       "The recording is not a well formed asciicast file.",
	"cast.limit":        "The recording is larger, longer or busier than go-slides reads (size, events, duration, terminal size, work).",
	"cast.version":      "The recording is of an asciicast version go-slides does not read (2 and 3 are).",
	"video.syntax":      "The video is not a well formed MP4 or WebM file, has no video track, or its #t= is not a time.",
	"video.limit":       "The video is larger, more deeply nested, or of a bigger picture than go-slides reads, or its poster costs more decoding than allowed.",
	"video.codec":       "The video's codec is not one a poster can be decoded for (H.264 only); the video is kept and a neutral picture stands in.",
	"video.path":        "A video must be a file in the deck's folder or an http(s) URL: not an absolute path, one that leaves the folder, or another scheme.",
	"git.verb":          "The git function takes one of describe, tag, commit, dirty, and at most one fallback string.",
	"git.norepo":        "The deck is not inside a git repository (or has no file on disk), so the git function has nothing to read.",
	"git.notag":         "The repository has no tag to name for HEAD.",
	"git.unavailable":   "The git function cannot read a repository in this build (WebAssembly).",
	"git.limit":         "The repository is larger than the git function reads, or reading it took longer than allowed.",
	"git.unreadable":    "The repository is damaged or holds something unsafe (a path outside the worktree, a corrupt index).",
	"cast.path":         "A recording must be a file in the deck's folder: not a URL, an absolute path or one that leaves it.",
}

// ThemeUnknownPrefix starts the build warning for a theme no theme set has:
// the one warning that is a string, not an error, so its code is told by this
// prefix (WarningCode), which slides.go writes the message with.
const ThemeUnknownPrefix = "theme "

// ThemeUnknown is that warning.
func ThemeUnknown(name, fallback string, known []string) string {
	return fmt.Sprintf("%s%q is not known; using %q (known: %v)", ThemeUnknownPrefix, name, fallback, known)
}

// WarningCode is the code of a build warning, "" when it has none.
func WarningCode(msg string) string {
	if strings.HasPrefix(msg, ThemeUnknownPrefix) && strings.Contains(msg, " is not known; using ") {
		return "theme.unknown"
	}
	// a recording's warning is written "<code>: <message>"
	if code, _, ok := strings.Cut(msg, ": "); ok && (strings.HasPrefix(code, "cast.") || strings.HasPrefix(code, "video.") || code == "file.missing") {
		if _, known := Codes[code]; known {
			return code
		}
	}
	return ""
}
