package tools

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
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

func TestSearchSkipsIgnoredFiles(t *testing.T) {
	e, call := setup(t)
	put(t, e, "kept.go", "needle\n")
	put(t, e, "out/ignored.go", "needle\n")
	put(t, e, "node_modules/dep.go", "needle\n")
	check := func(want string) {
		t.Helper()
		if out, err := call("glob", m{"pattern": "*.go"}); err != nil || out != want {
			t.Errorf("%q %v, want %q", out, err, want)
		}
	}
	check("kept.go\nout/ignored.go\n") // node_modules is skipped even without git

	put(t, e, ".gitignore", "out/\nnode_modules/\n")
	if out, err := exec.Command("git", "init", "-q", e.Root).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	check("kept.go\n")
	// Asking for an ignored directory by name still searches it.
	if out, err := call("grep", m{"pattern": "needle", "path": "out"}); err != nil || out != "out/ignored.go:1:needle\n" {
		t.Errorf("%q %v", out, err)
	}
}

func TestGlobSkipsDeletedFiles(t *testing.T) {
	e, call := setup(t)
	put(t, e, "kept.go", "package a\n")
	deleted := put(t, e, "deleted.go", "package a\n")
	for _, args := range [][]string{{"init", "-q"}, {"add", "."}} {
		if out, err := exec.Command("git", append([]string{"-C", e.Root}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	if err := os.Remove(deleted); err != nil {
		t.Fatal(err)
	}
	if out, err := call("glob", m{"pattern": "*.go"}); err != nil || out != "kept.go\n" {
		t.Errorf("%q %v", out, err)
	}
}

func TestGrepStaysInside(t *testing.T) {
	e, call := setup(t)
	put(t, e, "dir/secret", "tracked\n")
	for _, args := range [][]string{{"init", "-q"}, {"add", "."}} {
		if out, err := exec.Command("git", append([]string{"-C", e.Root}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret"), []byte("hit"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Git still lists dir/secret after its folder became a link.
	if err := os.RemoveAll(filepath.Join(e.Root, "dir")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(e.Root, "dir")); err != nil {
		t.Fatal(err)
	}
	if out, err := call("grep", m{"pattern": "hit"}); err != nil || out != "No matches" {
		t.Errorf("%q %v", out, err)
	}
}

func TestGrepLimits(t *testing.T) {
	e, call := setup(t)
	put(t, e, "many", strings.Repeat("hit\n", 400))
	out, err := call("grep", m{"pattern": "hit"})
	if err != nil || strings.Count(out, ":hit\n") != 300 || !strings.Contains(out, "stopped at 300") {
		t.Errorf("%d matches, %v", strings.Count(out, ":hit\n"), err)
	}
	put(t, e, "many", "a\x00hit")
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret"), []byte("hit"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "secret"), filepath.Join(e.Root, "link")); err != nil {
		t.Fatal(err)
	}
	if out, _ := call("grep", m{"pattern": "hit"}); out != "No matches" {
		t.Errorf("searched a binary file or followed a link: %q", out)
	}
	_, err = call("grep", m{"pattern": "("})
	wantErr(t, err, "missing closing")
}

func TestGlobRegexp(t *testing.T) {
	for _, c := range []struct {
		pattern, path string
		want          bool
	}{
		{"a?.go", "x/ab.go", true}, {"a?.go", "a/.go", false},
		{"./src/*.go", "src/a.go", true}, {"src/*.go", "src/sub/a.go", false},
		{"src/**", "src/sub/a.go", true}, {"**/x/*.go", "x/a.go", true},
		{"a.go", "abgo", false}, {"é*(1).txt", "été(1).txt", true},
	} {
		re, err := globRegexp(c.pattern)
		if err != nil {
			t.Fatal(err)
		}
		if re.MatchString(c.path) != c.want {
			t.Errorf("%s on %s: got %v", c.pattern, c.path, !c.want)
		}
	}
	if _, err := globRegexp(""); err == nil {
		t.Error("accepted an empty pattern")
	}
}
