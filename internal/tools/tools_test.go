package tools

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func setup(t *testing.T) (*Env, func(name string, in any) (string, error)) {
	t.Helper()
	e, err := NewEnv(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return e, func(name string, in any) (string, error) {
		raw, _ := json.Marshal(in)
		for _, tool := range e.All() {
			if tool.Name == name {
				c, err := tool.Plan(raw)
				if err != nil {
					return "", err
				}
				return c.Run(context.Background())
			}
		}
		t.Fatalf("no tool %s", name)
		return "", nil
	}
}

type m = map[string]any

func put(t *testing.T, e *Env, name, content string) string {
	t.Helper()
	p := filepath.Join(e.Root, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func wantErr(t *testing.T, err error, part string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), part) {
		t.Fatalf("got error %v, want one containing %q", err, part)
	}
}

func TestEdit(t *testing.T) {
	e, call := setup(t)
	p := put(t, e, "a.txt", "one\ntwo\ntwo\n")
	os.Chmod(p, 0o755)

	_, err := call("edit_file", m{"path": "a.txt", "old_text": "one", "new_text": "1"})
	wantErr(t, err, "read this file")
	if out, err := call("read_file", m{"path": "a.txt"}); err != nil || !strings.HasPrefix(out, "1\tone\n2\ttwo\n") {
		t.Fatal(out, err)
	}
	_, err = call("edit_file", m{"path": "a.txt", "old_text": "two", "new_text": "2"})
	wantErr(t, err, "occurs 2 times")
	if _, err = call("edit_file", m{"path": "a.txt", "old_text": "two", "new_text": "2", "replace_all": true}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(p); string(b) != "one\n2\n2\n" {
		t.Fatalf("got %q", b)
	}
	if info, _ := os.Stat(p); info.Mode().Perm() != 0o755 {
		t.Fatal("the file mode changed")
	}
	put(t, e, "a.txt", "changed elsewhere")
	_, err = call("edit_file", m{"path": "a.txt", "old_text": "changed", "new_text": "x"})
	wantErr(t, err, "changed since")
	_, err = call("write_file", m{"path": "a.txt", "content": "x"})
	wantErr(t, err, "changed since")
}

func TestReadParts(t *testing.T) {
	e, call := setup(t)
	put(t, e, "a", "1\n2\n3\n4\n")
	out, err := call("read_file", m{"path": "a", "offset": 2, "limit": 2})
	if err != nil || out != "2\t2\n3\t3\n[lines 2-3 of 4; continue with offset 4]" {
		t.Fatalf("%q %v", out, err)
	}
	put(t, e, "bin", "a\x00b")
	_, err = call("read_file", m{"path": "bin"})
	wantErr(t, err, "binary")
}

func TestInputIsValidated(t *testing.T) {
	e, _ := setup(t)
	for _, tool := range e.All() {
		for _, bad := range []string{`{}`, `null`, `[`, `{"nope":1}`, ``} {
			if _, err := tool.Plan(json.RawMessage(bad)); err == nil {
				t.Errorf("%s accepted %q", tool.Name, bad)
			}
		}
		for _, r := range tool.Required {
			if tool.Properties[r] == nil {
				t.Errorf("%s requires undeclared %s", tool.Name, r)
			}
		}
	}
}

func TestPathsOutsideRootNeedApproval(t *testing.T) {
	e, _ := setup(t)
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(e.Root, "link")); err != nil {
		t.Fatal(err)
	}
	put(t, e, "in", "x")
	for path, ask := range map[string]bool{"in": false, "missing/x": false, "..": true, "link/x": true, "/etc/hosts": true} {
		raw, _ := json.Marshal(m{"path": path})
		c, err := e.readFile().Plan(raw)
		if err != nil {
			t.Fatal(path, err)
		}
		if c.Ask != ask {
			t.Errorf("%s: Ask = %v", path, c.Ask)
		}
	}
	raw, _ := json.Marshal(m{"path": "link/new", "content": "x"})
	c, err := e.writeFile().Plan(raw)
	if err != nil || c.AlwaysKey != "" {
		t.Fatalf("a write through a symlink must be approved each time: %v %v", c, err)
	}
	os.Symlink(filepath.Join(outside, "gone"), filepath.Join(e.Root, "dangling"))
	raw, _ = json.Marshal(m{"path": "dangling", "content": "x"})
	_, err = e.writeFile().Plan(raw)
	wantErr(t, err, "dangling")
}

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

func TestBash(t *testing.T) {
	t.Setenv("ANTHROPIC_API_KEY", "secret")
	e, call := setup(t)
	if out, err := call("bash", m{"command": "pwd; echo err >&2; echo \"key=$ANTHROPIC_API_KEY\""}); err != nil || out != e.Root+"\nerr\nkey=\n" {
		t.Fatalf("%q %v", out, err)
	}
	_, err := call("bash", m{"command": "echo no; exit 3"})
	wantErr(t, err, "exit code 3\nno")
	out, err := call("bash", m{"command": "head -c 1000000 /dev/zero | tr '\\0' x; echo END"})
	if err != nil || len(out) > maxOutput+100 || !strings.HasSuffix(out, "END\n") {
		t.Fatal(len(out), err)
	}
}

func TestBashStopsWholeGroup(t *testing.T) {
	e, call := setup(t)
	start := time.Now()
	_, err := call("bash", m{"command": "(sleep 3; touch late) & sleep 30", "timeout_seconds": 1})
	wantErr(t, err, "timed out")
	if _, err := call("bash", m{"command": "(sleep 3; touch late) >/dev/null 2>&1 &"}); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Fatalf("took %s", d)
	}
	time.Sleep(3500 * time.Millisecond)
	if _, err := os.Stat(filepath.Join(e.Root, "late")); err == nil {
		t.Fatal("a background child outlived the command")
	}
}
