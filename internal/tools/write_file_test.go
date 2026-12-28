package tools

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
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

func TestReplacingNeedsTheWholeFile(t *testing.T) {
	e, call := setup(t)
	const refused = "only part"
	read := func(in m) {
		t.Helper()
		in["path"] = "a"
		if _, err := call("read_file", in); err != nil {
			t.Fatal(err)
		}
	}
	write := func(want string) {
		t.Helper()
		_, err := call("write_file", m{"path": "a", "content": "new\n"})
		if want != "" {
			wantErr(t, err, want)
		} else if err != nil {
			t.Fatal(err)
		}
	}

	p := put(t, e, "a", "1\n2\n3\n4\n")
	read(m{"offset": 3})
	write(refused)
	read(m{"limit": 1})
	write(refused) // line 2 is missing
	if b, _ := os.ReadFile(p); string(b) != "1\n2\n3\n4\n" {
		t.Fatalf("got %q", b)
	}
	read(m{"offset": 2, "limit": 1})
	read(m{"limit": 1}) // reading a part again forgets nothing
	write("")

	// An edit works after reading a part, but does not count as reading the rest.
	put(t, e, "a", "1\n2\n3\n")
	read(m{"limit": 1})
	if _, err := call("edit_file", m{"path": "a", "old_text": "1", "new_text": "one"}); err != nil {
		t.Fatal(err)
	}
	write(refused)
	read(m{})
	if _, err := call("edit_file", m{"path": "a", "old_text": "one", "new_text": "1"}); err != nil {
		t.Fatal(err)
	}
	write("")

	put(t, e, "a", "1\n"+strings.Repeat("x", maxReadBytes)+"\n3\n")
	read(m{})
	write(refused) // the long line was cut
}

func TestApprovalSaysThatAFileIsReplaced(t *testing.T) {
	e, _ := setup(t)
	path := put(t, e, "a", "old\n")
	if _, err := e.read(path, 1, 0); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]string{"a": "replace all of a (1 bytes, now 4)", "b": "write b (1 bytes)"} {
		raw, _ := json.Marshal(m{"path": path, "content": "x"})
		if c, err := e.writeFile().Plan(raw); err != nil || c.Summary != want {
			t.Errorf("%+v %v, want %q", c, err, want)
		}
	}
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
