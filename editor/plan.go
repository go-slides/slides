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
	Op     string `json:"op"`
	ID     string `json:"id"`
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
		return fail("bad-request", "unknown op "+g.Op)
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
			return fail("bad-request", "unknown unit "+a.s.Unit)
		}
		*a.dst = &edit.Dim{Value: a.s.Value, Unit: u}
	}
	m := r.fs()
	cfg, err := r.config(m)
	if err != nil {
		res.Diagnostics = Diagnose(err, r.Path, r.Source)
		return fail("parse", err.Error())
	}
	po := cfg.Parse
	po.NoEmoji = po.NoEmoji || cfg.NoEmoji
	d, err := deck.Parse([]byte(r.Source), po)
	if err != nil {
		res.Diagnostics = Diagnose(err, r.Path, r.Source)
		return fail("parse", err.Error())
	}
	edits, err := edit.Plan(r.Source, d, op)
	if err != nil {
		for _, c := range planCodes {
			if errors.Is(err, c.err) {
				return fail(c.code, err.Error())
			}
		}
		return fail("bad-request", err.Error())
	}
	if edits != nil {
		res.Edits = edits
	}
	return res
}
