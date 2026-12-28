package tools

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestWriteFile(t *testing.T) {
	e, call := setup(t)
	if _, err := call("write_file", m{"path": "new/dir/a.txt", "content": "one"}); err != nil {
		t.Fatal(err)
	}
	// The model knows what it just wrote, so it may write again without reading.
	if _, err := call("write_file", m{"path": "new/dir/a.txt", "content": "two"}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(e.Root, "new/dir/a.txt")); string(b) != "two" {
		t.Fatalf("got %q", b)
	}
	put(t, e, "unread", "x")
	_, err := call("write_file", m{"path": "unread", "content": "y"})
	wantErr(t, err, "read this file")
	_, err = call("write_file", m{"path": "new", "content": "y"})
	wantErr(t, err, "not a regular file")
}

func TestApprovalShowsTheChange(t *testing.T) {
	e, call := setup(t)
	put(t, e, "a", "old\n")
	if _, err := call("read_file", m{"path": "a"}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		tool Tool
		in   m
		want string
	}{
		{e.editFile(), m{"path": "a", "old_text": "old", "new_text": "new\ner"}, "- old\n+ new\n+ er\n"},
		{e.writeFile(), m{"path": "b", "content": "x\ny\n"}, "+ x\n+ y\n"},
		{e.writeFile(), m{"path": "b", "content": ""}, ""},
		{e.bash(), m{"command": "a\nb"}, "  a\n  b\n"},
	} {
		raw, _ := json.Marshal(c.in)
		got, err := c.tool.Plan(raw)
		if err != nil {
			t.Fatal(err)
		}
		if !got.Ask || got.Kind == Read || got.Detail != c.want {
			t.Errorf("%s: %+v, want detail %q", c.tool.Name, got, c.want)
		}
	}
}
