// Package edit turns a gesture on a rendered slide element (today: resizing an
// image) into the minimal text edit of the deck file, and applies and undoes
// such edits. The text is the only state: nothing here keeps a model.
//
// The laws it keeps (design doc §3), each held by a property test or a fuzzer:
//
//  1. Locality: Apply(src, edits) differs from src only inside the target span.
//  2. Correctness: what the deck says after the edit is what the gesture asked.
//  3. No-op stability: a gesture that changes nothing plans no edit.
//  4. Inverse: Apply(Apply(src, E), Inverse(src, E)) == src.
//
// One gesture is one []TextEdit, applied as one step (one undo step).
package edit

import (
	"errors"
	"fmt"

	"github.com/go-slides/slides/deck"
)

// TextEdit replaces src[Start:End] with Text. An insertion has Start == End.
type TextEdit struct {
	Start int    `json:"start"`
	End   int    `json:"end"`
	Text  string `json:"text"`
	// StartUTF16 and EndUTF16 are Start and End in UTF-16 code units of the
	// source, for JavaScript hosts. Plan in the editor package fills them, and
	// Inverse fills them for the edited text; Apply ignores them.
	StartUTF16 int `json:"startUtf16"`
	EndUTF16   int `json:"endUtf16"`
}

// Errors returned by Plan and Apply.
var (
	// ErrBadEdit: edits out of bounds, overlapping or out of order.
	ErrBadEdit = errors.New("edit: edits out of bounds, overlapping or unordered")
	// ErrNoSpanMap: the deck was parsed without deck.Options.SpanMap, or does
	// not belong to the source.
	ErrNoSpanMap = errors.New("edit: the deck has no span map for this source")
	// ErrNoTarget: no such image in the deck.
	ErrNoTarget = errors.New("edit: no such image")
	// ErrLocked: the element is produced by a template or normalised, so it
	// has no text of its own to edit.
	ErrLocked = errors.New("edit: the element is locked (templated or normalised)")
	// ErrBadSize: a size that is not a finite number in range.
	ErrBadSize = errors.New("edit: size out of range")
	// ErrUnsupported: a size the renderer would ignore for this image (a
	// percentage on an inline image: only a background image takes one).
	ErrUnsupported = errors.New("edit: the renderer ignores this size on this image")
	// ErrUnsafe: the text edit would not read back as the gesture asked (the
	// context of the image changes how its alternative text is read).
	ErrUnsafe = errors.New("edit: the edit does not read back as asked")
)

func check(n int, edits []TextEdit) error {
	prev := 0
	for _, e := range edits {
		if e.Start < prev || e.End < e.Start || e.End > n {
			return fmt.Errorf("%w: [%d,%d) in %d bytes after %d", ErrBadEdit, e.Start, e.End, n, prev)
		}
		prev = e.End
	}
	return nil
}

// Apply returns src with the edits applied. The edits must be in order, inside
// src and not overlapping (several insertions at one offset are allowed and
// land in the given order).
func Apply(src string, edits []TextEdit) (string, error) {
	if err := check(len(src), edits); err != nil {
		return "", err
	}
	if len(edits) == 0 {
		return src, nil
	}
	n := len(src)
	for _, e := range edits {
		n += len(e.Text) - (e.End - e.Start)
	}
	b := make([]byte, 0, n)
	pos := 0
	for _, e := range edits {
		b = append(b, src[pos:e.Start]...)
		b = append(b, e.Text...)
		pos = e.End
	}
	b = append(b, src[pos:]...)
	return string(b), nil
}

// Inverse returns the edits that, applied to Apply(src, edits), give src back.
// Their offsets are in the edited text, in bytes and in UTF-16 code units
// (StartUTF16, EndUTF16), so a JavaScript host can undo with them.
func Inverse(src string, edits []TextEdit) ([]TextEdit, error) {
	if err := check(len(src), edits); err != nil {
		return nil, err
	}
	inv := make([]TextEdit, len(edits))
	shift := 0
	for i, e := range edits {
		s := e.Start + shift
		inv[i] = TextEdit{Start: s, End: s + len(e.Text), Text: src[e.Start:e.End]}
		shift += len(e.Text) - (e.End - e.Start)
	}
	// The offsets of the edited text, which is where the inverse applies. The
	// edits are in order and apart, so one pass counts the units once. Apply
	// cannot fail: check, its only refusal, passed above.
	after, _ := Apply(src, edits)
	pos, units := 0, 0
	for i := range inv {
		units += utf16Len(after[pos:inv[i].Start])
		inv[i].StartUTF16 = units
		units += utf16Len(after[inv[i].Start:inv[i].End])
		inv[i].EndUTF16 = units
		pos = inv[i].End
	}
	return inv, nil
}

// utf16Len is the length of s in UTF-16 code units.
func utf16Len(s string) int {
	n := 0
	for _, r := range s {
		n++
		if r >= 0x10000 {
			n++
		}
	}
	return n
}

// Op is a gesture the package can plan.
type Op interface {
	plan(src string, d *deck.Deck) ([]TextEdit, error)
}

// Plan returns the text edits for op on src. d must come from
// deck.Parse(src, deck.Options{SpanMap: true, ...}) of the same src.
func Plan(src string, d *deck.Deck, op Op) ([]TextEdit, error) {
	if d == nil || op == nil {
		return nil, ErrNoSpanMap
	}
	return op.plan(src, d)
}
