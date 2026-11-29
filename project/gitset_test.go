package project

import (
	"strings"
	"testing"

	"github.com/go-slides/slides/vfs"
)

func TestLoadGitSets(t *testing.T) {
	cfg, err := Load(p("deck.md"), Options{FS: vfs.NewMap(nil), Sets: []string{"git.describe=v9.9.9", "git.dirty=true", "git.commit=abcdef0", "version=v1"}})
	if err != nil {
		t.Fatal(err)
	}
	d := cfg.Parse.Data
	if d["git.describe"] != "v9.9.9" || d["git.dirty"] != true || d["git.commit"] != "abcdef0" || d["version"] != "v1" {
		t.Fatalf("data %v", d)
	}
	for set, want := range map[string]string{
		"git.dirty=maybe":  "true or false",
		"git.commit=xyz":   "hexadecimal",
		"git.nothing=1":    "unknown git override",
		"git.describe=":    "1 to 256",
		"git.tag=a\x01b":   "control",
		"git.commit=12345": "", // five digits: accepted
	} {
		_, err := Load(p("deck.md"), Options{FS: vfs.NewMap(nil), Sets: []string{set}})
		switch {
		case want == "" && err != nil:
			t.Errorf("--set %q: %v", set, err)
		case want != "" && (err == nil || !strings.Contains(err.Error(), want)):
			t.Errorf("--set %q: error %v, want %q", set, err, want)
		}
	}
}
