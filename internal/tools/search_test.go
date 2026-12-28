package tools

import (
	"testing"
)

func TestSearch(t *testing.T) {
	e, call := setup(t)
	put(t, e, "a.go", "package a\n")
	put(t, e, "sub/deep/b.go", "package b\nfunc B() {}\n")
	put(t, e, "sub/c.txt", "package c\n")
	for pattern, want := range map[string]string{
		"*.go": "a.go\nsub/deep/b.go\n", "sub/*.txt": "sub/c.txt\n",
		"sub/**/*.go": "sub/deep/b.go\n", "*.rs": "No files matched",
	} {
		if out, err := call("glob", m{"pattern": pattern}); err != nil || out != want {
			t.Errorf("glob %s: %q %v", pattern, out, err)
		}
	}
	out, err := call("grep", m{"pattern": `func \w+`, "glob": "*.go"})
	if err != nil || out != "sub/deep/b.go:2:func B() {}\n" {
		t.Fatalf("%q %v", out, err)
	}
	if out, _ = call("grep", m{"pattern": "package", "path": "sub/c.txt"}); out != "sub/c.txt:1:package c\n" {
		t.Fatalf("%q", out)
	}
}
