package editor

import (
	"errors"

	"github.com/go-slides/slides/deck"
	"github.com/go-slides/slides/edit"
)

// Size is a length in a Gesture: Value in Unit "px" (the default, also "") or
// "%".
type Size struct {
	Value float64 `json:"value"`
	Unit  string  `json:"unit,omitempty"`
}

// Gesture is what the user did on the preview, as plain data.
type Gesture struct {
	// Op is "resize": set the size of the image ID (an id of Result.Images)
	// through its w: and h: keywords. A nil Width or Height leaves that axis
	// alone.
	Op string `json:"op"`
	ID string `json:"id"`
	// Digest is Result.Digest of the render the ID was read from. It is
	// required: Plan refuses (code "stale", ErrStale) a gesture whose digest is
	// not that of the Source it is given, so an id of an older text cannot
	// silently edit another image.
	Digest string `json:"digest"`
	Width  *Size  `json:"width,omitempty"`
	Height *Size  `json:"height,omitempty"`
}

// PlanResult is the text change a gesture makes.
type PlanResult struct {
	// Edits are replacements of byte ranges of the request's Source, in order,
	// not overlapping: apply them together, as one undo step. Empty when the
	// gesture changes nothing (then Error is empty too).
	Edits []edit.TextEdit `json:"edits"`
	// Error and Code say why there is no edit. Codes: "bad-request" (unknown
	// Op, unit or id), "no-target", "locked" (a template made it: edit the
	// source), "bad-size", "unsupported" (the renderer ignores that size on
	// that image), "unsafe" (the text around the image would read it
	// differently: edit the source), "stale" (the ids are not those of this
	// Source), "parse" (the deck does not parse; see Diagnostics).
	Error       string       `json:"error,omitempty"`
	Code        string       `json:"code,omitempty"`
	Diagnostics []Diagnostic `json:"diagnostics,omitempty"`
}

// ErrStale is the refusal of a Gesture planned against a Source other than the
// one its ids were read from (its Digest differs): render again, then plan.
var ErrStale = errors.New("editor: the gesture was made on another version of the text")

var planCodes = []struct {
	err  error
	code string
}{
	{edit.ErrNoTarget, "no-target"},
	{edit.ErrLocked, "locked"},
	{edit.ErrBadSize, "bad-size"},
	{edit.ErrUnsupported, "unsupported"},
	{edit.ErrUnsafe, "unsafe"},
	{edit.ErrNoSpanMap, "stale"},
	{edit.ErrBadEdit, "stale"},
}

// parseDeck parses the request's deck with a span map, as Render's build does.
func parseDeck(r Request) (*deck.Deck, error) {
	cfg, err := r.config(r.fs())
	if err != nil {
		return nil, err
	}
	po := cfg.Parse
	po.NoEmoji = po.NoEmoji || cfg.NoEmoji
	return deck.Parse([]byte(r.Source), po)
}

// Plan turns a gesture into the text edit that makes it, for the Source of
// the request (the text the gesture's ids were read from). It parses the deck
// once and renders nothing. The editor applies the edits as it applies a
// keystroke; the deck is then rendered again, as it is after any change.
func Plan(r Request, g Gesture) PlanResult {
	res := PlanResult{Edits: []edit.TextEdit{}}
	fail := func(code, msg string) PlanResult {
		res.Code, res.Error = code, msg
		return res
	}
	if g.Op != "resize" {
		return fail("bad-request", errBadRequest)
	}
	op := edit.Resize{Image: g.ID}
	for _, a := range []struct {
		s   *Size
		dst **edit.Dim
	}{{g.Width, &op.Width}, {g.Height, &op.Height}} {
		if a.s == nil {
			continue
		}
		u := edit.Unit(a.s.Unit)
		if u != "" && u != edit.Px && u != edit.Pct {
			return fail("bad-request", errBadRequest)
		}
		*a.dst = &edit.Dim{Value: a.s.Value, Unit: u}
	}
	d, err := parseDeck(r)
	if err != nil {
		res.Diagnostics = Diagnose(err, r.Path, r.Source)
		return fail("parse", errParse)
	}
	// The ids are checked against the layout this parse gives, not only against
	// the inputs: a template can move them with what it reads outside the request.
	if g.Digest != digestOf(r, d) {
		return fail("stale", ErrStale.Error())
	}
	edits, err := edit.Plan(r.Source, d, op)
	if err != nil {
		for _, c := range planCodes {
			if errors.Is(err, c.err) {
				return fail(c.code, c.err.Error())
			}
		}
		return fail("bad-request", errBadRequest)
	}
	for i := range edits {
		edits[i].StartUTF16 = d.UTF16(edits[i].Start)
		edits[i].EndUTF16 = d.UTF16(edits[i].End)
	}
	if edits != nil {
		res.Edits = edits
	}
	return res
}

// The messages of a PlanResult are fixed: what a parser or a template said may
// quote the text, or what a template read, and is never sent back.
const (
	errBadRequest = "editor: the gesture is not understood"
	errParse      = "editor: the deck does not parse"
)
