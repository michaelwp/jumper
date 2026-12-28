package cli

import (
	"errors"
	"strings"
	"testing"

	"jumper/internal/agent"
	"jumper/internal/tools"
)

var paints = screen{color: true}

func TestCodeBlocks(t *testing.T) {
	change := &tools.Call{Kind: tools.Change, Detail: "! careful\n  same\n- old\n+ new\n"}
	if got := paints.detail(change); got != "  \x1b[1;33m! careful\x1b[0m\n\n    \x1b[94m  same\x1b[0m\n    \x1b[31m- old\x1b[0m\n    \x1b[32m+ new\x1b[0m\n\n" {
		t.Errorf("%q", got)
	}
	if got := (screen{}).detail(change); got != "  ! careful\n\n      same\n    - old\n    + new\n\n" {
		t.Errorf("without color: %q", got)
	}
	// Lines of a command are not changes, whatever they start with.
	command := &tools.Call{Kind: tools.Command, Detail: "  + x\n  \n  - y\n"}
	if got := paints.detail(command); got != "\n    \x1b[94m+ x\x1b[0m\n\n    \x1b[94m- y\x1b[0m\n\n" {
		t.Errorf("%q", got)
	}
	for detail, want := range map[string]string{"": "", "! only\n": "  ! only\n"} {
		if got := (screen{}).detail(&tools.Call{Kind: tools.Read, Detail: detail}); got != want {
			t.Errorf("%q gave %q", detail, got)
		}
	}
	long := &tools.Call{Kind: tools.Change, Detail: strings.Repeat("+ x\n", 25)}
	if got := (screen{}).preview(long); strings.Count(got, "+ x\n") != 20 || !strings.HasSuffix(got, "... 5 more lines\n\n") {
		t.Errorf("%q", got)
	}
	long.Detail = strings.Repeat("+ x\n", 20)
	if got := (screen{}).preview(long); strings.Contains(got, "more") {
		t.Errorf("%q", got)
	}
}

// Text that is easy to mix up must not look the same.
func TestKindsLookDifferent(t *testing.T) {
	seen := map[string]agent.Note{}
	for _, kind := range []agent.Note{agent.NoteProgress, agent.NoteRead, agent.NoteChange, agent.NoteCommand, agent.NoteError} {
		got := paints.note(kind, "x")
		if other, found := seen[got]; found {
			t.Errorf("notes %d and %d look the same", kind, other)
		}
		seen[got] = kind
		if got := (screen{}).note(kind, "one\ntwo"); got != "  · one\n    two\n" {
			t.Errorf("without color: %q", got)
		}
	}
	if got := paints.failure(errors.New("a\x1b[2J")); strings.Contains(got, "\x1b[2J") {
		t.Errorf("escape got through: %q", got)
	}
}

func TestHighlighter(t *testing.T) {
	const code, quiet, bold, red, green = "\x1b[94m", "\x1b[2m", "\x1b[1m", "\x1b[31m", "\x1b[32m"
	for _, c := range []struct{ in, want string }{
		{"plain\n", "plain\n"},
		{"use `go test` now\n", "use " + code + "`go test`" + reset + " now\n"},
		{"`a` b", code + "`a`" + reset + " b"},
		{"open `code\nnext\n", "open " + code + "`code" + reset + "\nnext\n"}, // ends with the line
		{"## Title\ntext\n", bold + "## Title" + reset + "\ntext\n"},
		{"#include\n", "#include\n"},
		{ // space is added around the block
			"a\n```go\nx := `y`\n\n  z\n```\nb\n",
			"a\n\n" + quiet + "```go" + reset + "\n    " + code + "x := `y`" + reset + "\n\n    " + code + "  z" + reset + "\n" + quiet + "```" + reset + "\n\nb\n",
		},
		{ // but not twice
			"a\n\n```\nx\n```\n\nb\n",
			"a\n\n" + quiet + "```" + reset + "\n    " + code + "x" + reset + "\n" + quiet + "```" + reset + "\n\nb\n",
		},
		{
			"```diff\n x\n-y\n+z\n```\n",
			quiet + "```diff" + reset + "\n    " + code + " x" + reset + "\n    " + red + "-y" + reset + "\n    " + green + "+z" + reset + "\n" + quiet + "```" + reset + "\n",
		},
		{"``\n#\n  \n", code + "`" + "`" + reset + "\n#\n  \n"},
	} {
		var whole, pieces strings.Builder
		h := &highlighter{w: &whole, color: true}
		if n, err := h.Write([]byte(c.in)); err != nil || n != len(c.in) {
			t.Errorf("wrote %d, %v", n, err)
		}
		if whole.String() != c.want {
			t.Errorf("%q:\n got %q\nwant %q", c.in, whole.String(), c.want)
		}
		h = &highlighter{w: &pieces, color: true}
		for _, r := range c.in {
			if _, err := h.Write([]byte(string(r))); err != nil {
				t.Fatal(err)
			}
		}
		if pieces.String() != whole.String() {
			t.Errorf("in pieces: %q", pieces.String())
		}
		var off strings.Builder
		if _, err := (&highlighter{w: &off}).Write([]byte(c.in)); err != nil || off.String() != c.in {
			t.Errorf("without color: %q", off.String())
		}
	}
}

// Claude does not always put code between ``` lines.
func TestIndentedCode(t *testing.T) {
	const code, red, green = "\x1b[94m", "\x1b[31m", "\x1b[32m"
	for _, c := range []struct{ in, want string }{
		{ // a proposed fix, as it was written in a real session
			"Fix:\n\n  -  if a {\n  -  }\n  +  // `b`\n  +  }\n     same\n\nUse `x`.\n",
			"Fix:\n\n  " + red + "  -  if a {" + reset + "\n  " + red + "  -  }" + reset + "\n  " + green + "  +  // `b`" + reset + "\n  " + green + "  +  }" + reset + "\n  " + code + "     same" + reset + "\n\nUse " + code + "`x`" + reset + ".\n",
		},
		{"Run:\n\n    go test\n\n    ls -l\n", "Run:\n\n  " + code + "    go test" + reset + "\n\n  " + code + "    ls -l" + reset + "\n"},
		{"Flags:\n\n  -v  more\n", "Flags:\n\n  " + code + "  -v  more" + reset + "\n"}, // not a removed line
		// These are not code.
		{"Do:\n\n  - one\n  - two\n\n  1. three\n", "Do:\n\n  - one\n  - two\n\n  1. three\n"},
		{"- one\n\n  more on one\n- two\n  wrapped\n", "- one\n\n  more on one\n- two\n  wrapped\n"},
		{"1. one\n\n   more\n", "1. one\n\n   more\n"},
		{"text\n  wrapped\n", "text\n  wrapped\n"},
		{"12\n-\n", "12\n-\n"},
	} {
		var whole, pieces strings.Builder
		if _, err := (&highlighter{w: &whole, color: true}).Write([]byte(c.in)); err != nil || whole.String() != c.want {
			t.Errorf("%q: %v\n got %q\nwant %q", c.in, err, whole.String(), c.want)
		}
		h := &highlighter{w: &pieces, color: true}
		for _, r := range c.in {
			if _, err := h.Write([]byte(string(r))); err != nil {
				t.Fatal(err)
			}
		}
		if pieces.String() != whole.String() {
			t.Errorf("in pieces: %q", pieces.String())
		}
	}
}

func TestHighlighterRestarts(t *testing.T) {
	var out strings.Builder
	h := &highlighter{w: &out, color: true}
	write := func(s string) {
		if _, err := h.Write([]byte(s)); err != nil {
			t.Fatal(err)
		}
	}
	write("```\ncut off\n")
	h.restart()
	out.Reset()
	write("plain\n")
	if out.String() != "plain\n" {
		t.Errorf("%q", out.String())
	}
}
