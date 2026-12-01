package interp

import (
	"strconv"
	"strings"
	"text/template"

	"github.com/go-slides/slides/diag"
)

// Line marks tag the template's own lines so that, after execution, every
// output line can be traced back to the source line that produced it: a
// line copied as it is, a line a {{range}} repeated, or the first line of
// what an {{include}} brought in. Like the sentinels they live in the
// private-use area, and they are removed before anyone sees the output.
const (
	lineOpen  = ""
	lineClose = ""
)

// ExpandLines is Expand, also returning the source line (0-based, in src)
// of each output line. Lines a template generates without copying a source
// line (an included fragment, the inside of a code block) take the line of
// the last source line before them.
//
// A line whose first action trims the whitespace before it ({{- ...) is
// not marked: a mark there would stop the trim and change the output.
// Errors are those of Expand, with Expand's columns.
func ExpandLines(src string, opts Options) (string, []int, error) {
	s, lines, _, err := ExpandLinesOwn(src, opts)
	return s, lines, err
}

// ExpandLinesOwn is ExpandLines, also returning for each output line whether
// it starts with a mark of its own: a line of src copied (whole, or with
// actions expanded inside it), as opposed to one that took the source line
// of the last mark before it (an included fragment, a trimmed line). A host
// that wants byte spans checks such a line's text against its source line.
func ExpandLinesOwn(src string, opts Options) (string, []int, []bool, error) {
	opts = withLimits(opts)
	var masked []string
	body := src
	if !opts.Code {
		body, masked = maskCode(src, opts.Delims)
	}
	marked := markLines(body, opts.Delims)
	out, err := execute(marked, opts)
	if err != nil {
		// The marks shift the columns errors report: fail the way Expand
		// does. (Should the marked template alone fail, the expansion
		// comes back unmapped rather than not at all.)
		opts.lim = nil // the failed run's spending is not the next one's
		s, err := Expand(src, opts)
		return s, nil, nil, err
	}
	text, lines, own := unmarkLinesOwn(out)
	return unmaskCode(text, masked), lines, own, nil
}

// markLines puts a mark at the start of every line of a (masked) template
// that is outside an action and outside a code placeholder.
func markLines(body string, delims [2]string) string {
	left, right := delims[0], delims[1]
	if left == "" {
		left = "{{"
	}
	if right == "" {
		right = "}}"
	}
	var b strings.Builder
	b.Grow(len(body) + len(body)/8)
	inAction, inMask := false, false
	// trimming is set after an action that trims the white space after it
	// (-}}): a mark there would stop the trim, so none is written before
	// the next character that is not white space.
	trimming := false
	var quote byte // the quote of a string inside an action, 0 if none
	line := 0
	atLineStart := true
	for i := 0; i < len(body); {
		if trimming && !strings.ContainsRune(" \t\r\n", rune(body[i])) {
			trimming = false
		}
		if atLineStart && !inAction && !inMask && !trimming {
			// {{- trims all the white space before it, blank lines
			// included: no mark on a line it would reach.
			rest := strings.TrimLeft(body[i:], " \t\r\n")
			if !strings.HasPrefix(rest, left+"-") {
				b.WriteString(lineOpen + strconv.Itoa(line) + lineClose)
			}
		}
		atLineStart = false
		// Outside an action, copy up to the next byte that can matter (a
		// line break, an action's or a placeholder's first byte) in one
		// write: most of a deck is plain text.
		if !inAction && !trimming {
			j := i
			for j < len(body) {
				c := body[j]
				if c == '\n' || c == maskOpen[0] || c == maskClose[0] || (!inMask && c == left[0]) {
					break
				}
				j++
			}
			if j > i {
				b.WriteString(body[i:j])
				i = j
				continue
			}
		}
		switch {
		case inAction && quote != 0:
			c := body[i]
			if c == '\\' && quote != '`' && i+1 < len(body) {
				b.WriteString(body[i : i+2])
				i += 2
				continue
			}
			if c == quote {
				quote = 0
			}
		case inAction && (body[i] == '"' || body[i] == '`' || body[i] == '\''):
			quote = body[i]
		case inAction && strings.HasPrefix(body[i:], right):
			inAction = false
			trimming = i > 0 && body[i-1] == '-'
			b.WriteString(right)
			i += len(right)
			continue
		case !inAction && !inMask && strings.HasPrefix(body[i:], left):
			inAction = true
			b.WriteString(left)
			i += len(left)
			continue
		case !inAction && strings.HasPrefix(body[i:], maskOpen):
			inMask = true
		case inMask && strings.HasPrefix(body[i:], maskClose):
			inMask = false
		}
		if body[i] == '\n' {
			line++
			atLineStart = true
		}
		b.WriteByte(body[i])
		i++
	}
	return b.String()
}

// unmarkLines removes the marks and returns, for each line of the result,
// the source line its first mark names, or the last mark before it.
func unmarkLines(s string) (string, []int) {
	t, lines, _ := unmarkLinesOwn(s)
	return t, lines
}

// unmarkLinesOwn is unmarkLines, also telling for each line of the result
// whether it carries a mark of its own (true) or takes the line of the last
// mark before it (false).
func unmarkLinesOwn(s string) (string, []int, []bool) {
	var b strings.Builder
	b.Grow(len(s))
	lines := []int{}
	var own []bool
	last, cur := 0, -1
	for i := 0; i < len(s); {
		// Copy a run free of marks and line breaks in one write.
		if c := s[i]; c != '\n' && c != lineOpen[0] {
			j := i + 1
			for j < len(s) && s[j] != '\n' && s[j] != lineOpen[0] {
				j++
			}
			b.WriteString(s[i:j])
			i = j
			continue
		}
		if strings.HasPrefix(s[i:], lineOpen) {
			end := strings.Index(s[i+len(lineOpen):], lineClose)
			if end >= 0 {
				if n, err := strconv.Atoi(s[i+len(lineOpen) : i+len(lineOpen)+end]); err == nil {
					last = n
					if cur < 0 {
						cur = n
					}
				}
				i += len(lineOpen) + end + len(lineClose)
				continue
			}
		}
		if s[i] == '\n' {
			o := cur >= 0
			if cur < 0 {
				cur = last
			}
			lines = append(lines, cur)
			own = append(own, o)
			cur = -1
		}
		b.WriteByte(s[i])
		i++
	}
	o := cur >= 0
	if cur < 0 {
		cur = last
	}
	lines = append(lines, cur)
	own = append(own, o)
	return b.String(), lines, own
}

// execute parses and runs a template body; Expand's core.
func execute(body string, opts Options) (string, error) {
	name := opts.Name
	if name == "" {
		name = "deck"
	}
	// the tick function is the template's own, not one a deck may document or call
	t := template.New(name).Option("missingkey=error").Funcs(Funcs(opts)).Funcs(template.FuncMap{tickName: opts.lim.tick})
	if opts.Delims[0] != "" || opts.Delims[1] != "" {
		t = t.Delims(opts.Delims[0], opts.Delims[1])
	}
	t, err := t.Parse(body)
	if err != nil {
		// text/template's parse errors are plain: the one that names a
		// function that does not exist is told from the rest here, where the
		// parser is called
		code := "template.syntax"
		if strings.Contains(err.Error(), "not defined") {
			code = "template.function"
		}
		return "", diag.Wrap(code, err)
	}
	if err := tickLoops(t); err != nil {
		return "", err
	}
	var buf limitWriter
	if err := t.Execute(&buf, opts.Data); err != nil {
		return "", diag.Wrap("template.exec", err)
	}
	return buf.String(), nil
}
