package tools

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestEdit(t *testing.T) {
	e, call := setup(t)
	p := put(t, e, "a.txt", "one\ntwo\ntwo\n")
	if err := os.Chmod(p, 0o755); err != nil {
		t.Fatal(err)
	}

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

func TestReadErrors(t *testing.T) {
	e, call := setup(t)
	put(t, e, "empty", "")
	if out, err := call("read_file", m{"path": "empty"}); err != nil || out != "[empty file]" {
		t.Errorf("%q %v", out, err)
	}
	put(t, e, "a", "1\n")
	for part, in := range map[string]m{
		"past the end":       {"path": "a", "offset": 9},
		"must be positive":   {"path": "a", "offset": -1},
		"no such file":       {"path": "gone"},
		"not a regular file": {"path": "."},
	} {
		_, err := call("read_file", in)
		wantErr(t, err, part)
	}
}

func TestEditErrors(t *testing.T) {
	e, call := setup(t)
	put(t, e, "a", "text")
	if _, err := call("read_file", m{"path": "a"}); err != nil {
		t.Fatal(err)
	}
	for part, in := range map[string]m{
		"must not be empty": {"path": "a", "old_text": "", "new_text": "x"},
		"are the same":      {"path": "a", "old_text": "text", "new_text": "text"},
		"was not found":     {"path": "a", "old_text": "gone", "new_text": "x"},
		"no such file":      {"path": "b", "old_text": "x", "new_text": "y"},
	} {
		_, err := call("edit_file", in)
		wantErr(t, err, part)
	}
}

// The user may take a while to approve, and the file can change meanwhile.
func TestEditChecksAgainAfterApproval(t *testing.T) {
	e, call := setup(t)
	p := put(t, e, "a", "text")
	if _, err := call("read_file", m{"path": "a"}); err != nil {
		t.Fatal(err)
	}
	c, err := e.editFile().Plan(json.RawMessage(`{"path":"a","old_text":"text","new_text":"new"}`))
	if err != nil {
		t.Fatal(err)
	}
	put(t, e, "a", "text, changed by someone")
	_, err = c.Run(context.Background())
	wantErr(t, err, "changed since")
	if b, _ := os.ReadFile(p); string(b) != "text, changed by someone" {
		t.Errorf("overwrote %q", b)
	}
}
