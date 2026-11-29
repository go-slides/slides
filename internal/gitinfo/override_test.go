package gitinfo

import (
	"strings"
	"testing"

	"github.com/go-slides/slides/diag"
)

func TestParseOverride(t *testing.T) {
	for _, c := range []struct {
		key, val string
		want     any
		bad      string // a substring of the error, "" for none
	}{
		{"git.describe", "v1.2.3-4-gabcdef0", "v1.2.3-4-gabcdef0", ""},
		{"git.tag", "v2.0.0", "v2.0.0", ""},
		{"git.commit", "abcdef0", "abcdef0", ""},
		{"git.commit", "ABCDEF0123456789", "ABCDEF0123456789", ""},
		{"git.commit", strings.Repeat("a", 64), strings.Repeat("a", 64), ""},
		{"git.dirty", "true", true, ""},
		{"git.dirty", "false", false, ""},
		{"git.dirty", "yes", nil, "true or false"},
		{"git.dirty", "", nil, "true or false"},
		{"git.commit", "xyz1234", nil, "hexadecimal"},
		{"git.commit", "abc", nil, "hexadecimal"},
		{"git.commit", strings.Repeat("a", 65), nil, "hexadecimal"},
		{"git.describe", "", nil, "1 to 256"},
		{"git.tag", strings.Repeat("v", 257), nil, "1 to 256"},
		{"git.tag", "v1\n2", nil, "control"},
		{"git.status", "x", nil, "unknown git override"},
		{"git.", "x", nil, "unknown git override"},
	} {
		v, ok, err := ParseOverride(c.key, c.val)
		if !ok {
			t.Errorf("%s=%q: not taken for a git override", c.key, c.val)
		}
		if c.bad != "" {
			if err == nil || !strings.Contains(err.Error(), c.bad) || diag.CodeOf(err) != "git.override" {
				t.Errorf("%s=%q: error %v, want git.override containing %q", c.key, c.val, err, c.bad)
			}
			continue
		}
		if err != nil || v != c.want {
			t.Errorf("%s=%q = %v, %v; want %v", c.key, c.val, v, err, c.want)
		}
	}
	// a key that is not a git override is none of its business
	if _, ok, err := ParseOverride("version", "v1"); ok || err != nil {
		t.Errorf("version: %v, %v", ok, err)
	}
	if _, ok, _ := ParseOverride("gitx", "v1"); ok {
		t.Error("gitx is not a git override")
	}
}

func TestOverride(t *testing.T) {
	data := map[string]any{"git.tag": "v1", "git.dirty": false, "git.commit": true, "git.describe": 3}
	if v, ok := Override(data, "tag"); !ok || v != "v1" {
		t.Errorf("tag: %v, %v", v, ok)
	}
	if v, ok := Override(data, "dirty"); !ok || v != false {
		t.Errorf("dirty: %v, %v", v, ok)
	}
	// a value of the wrong type (set by a --data file, not by --set) is not taken
	for _, verb := range []string{"commit", "describe", "missing"} {
		if v, ok := Override(data, verb); ok {
			t.Errorf("%s: taken as %v", verb, v)
		}
	}
	if _, ok := Override(nil, "tag"); ok {
		t.Error("no data")
	}
}
