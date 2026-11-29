package gitinfo

import (
	"strings"
)

// OverridePrefix starts the template-data keys that answer the git function
// without reading a repository: --set git.describe=v2.0.0 makes {{ git
// "describe" }} v2.0.0. It is for a build from a tarball or in a CI job that
// has no repository, or whose checkout is not the one to name.
const OverridePrefix = "git."

// maxOverrideLen bounds an override (a tag name or a description).
const maxOverrideLen = 256

// ParseOverride validates the --set pair key=value when key names a git
// override (it starts with OverridePrefix) and returns the value the git
// function gives: a string, or a bool for git.dirty. ok is false when key is
// not a git override at all. A key that starts with the prefix but is not one
// of the Verbs, or a value that is not valid for its verb, is a coded error
// (git.override).
//
//	git.describe  non-empty text, no control characters, at most 256 bytes
//	git.tag       the same
//	git.commit    4 to 64 hexadecimal digits
//	git.dirty     true or false
func ParseOverride(key, value string) (v any, ok bool, err error) {
	verb, found := strings.CutPrefix(key, OverridePrefix)
	if !found {
		return nil, false, nil
	}
	if !ValidVerb(verb) {
		return nil, true, errf("git.override", "--set %s: unknown git override (one of %s)", key, prefixed(Verbs))
	}
	switch verb {
	case "dirty":
		switch value {
		case "true":
			return true, true, nil
		case "false":
			return false, true, nil
		}
		return nil, true, errf("git.override", "--set %s=%q: want true or false", key, value)
	case "commit":
		if len(value) < 4 || len(value) > 64 || !isHex(value) {
			return nil, true, errf("git.override", "--set %s=%q: want 4 to 64 hexadecimal digits", key, value)
		}
		return value, true, nil
	}
	if value == "" || len(value) > maxOverrideLen {
		return nil, true, errf("git.override", "--set %s: want 1 to %d bytes", key, maxOverrideLen)
	}
	for _, r := range value {
		if r < 0x20 || r == 0x7f {
			return nil, true, errf("git.override", "--set %s: a control character in the value", key)
		}
	}
	return value, true, nil
}

func isHex(s string) bool {
	for _, r := range s {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') && (r < 'A' || r > 'F') {
			return false
		}
	}
	return true
}

func prefixed(verbs []string) string {
	out := make([]string, len(verbs))
	for i, v := range verbs {
		out[i] = OverridePrefix + v
	}
	return strings.Join(out, ", ")
}

// Override returns the answer data (the template data) holds for verb, set by
// --set git.<verb>=…, and whether it holds one. Only a value ParseOverride made
// is taken: a string for the text verbs, a bool for dirty.
func Override(data map[string]any, verb string) (any, bool) {
	v := data[OverridePrefix+verb] // absent: nil, which no case below takes
	switch v.(type) {
	case string:
		if verb != "dirty" {
			return v, true
		}
	case bool:
		if verb == "dirty" {
			return v, true
		}
	}
	return nil, false
}
