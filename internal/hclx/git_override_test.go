//go:build !js && !wasip1

package hclx

import "testing"

// --set git.<verb>=… answers git("<verb>") without reading a repository: in a
// directory that holds none, and in one that holds a tagged repository.
func TestGitFunctionOverride(t *testing.T) {
	data := map[string]any{"git.describe": "v9.9.9", "git.dirty": true, "git.commit": "abcdef0"}
	for _, dir := range []string{t.TempDir(), tagged(t)} {
		env := Env{BaseDir: dir, Data: data}
		for src, want := range map[string]string{
			`git("describe")`:         "v9.9.9",
			`git("commit")`:           "abcdef0",
			`"d=${git("dirty")}"`:     "d=true",
			`"${git("describe")}-x"`:  "v9.9.9-x",
			`git("describe", "none")`: "v9.9.9",
		} {
			body, err := Parse([]byte("v = "+src+"\n"), "t.hcl", hclInitial())
			if err != nil {
				t.Fatal(err)
			}
			v, err := Eval(body.Attributes["v"], env.Context())
			if err != nil {
				t.Fatalf("%s: %v", src, err)
			}
			if got := v.AsString(); got != want {
				t.Errorf("%s = %q, want %q", src, got, want)
			}
		}
	}
	// a verb that is not overridden is still read from the repository
	body, _ := Parse([]byte("v = git(\"tag\")\n"), "t.hcl", hclInitial())
	v, err := Eval(body.Attributes["v"], Env{BaseDir: tagged(t), Data: data}.Context())
	if err != nil || v.AsString() != "v1.2.3" {
		t.Fatalf("tag: %v, %v", v, err)
	}
}
