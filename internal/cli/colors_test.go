package cli

import (
	"errors"
	"strings"
	"testing"

	"jumper/internal/agent"
	"jumper/internal/tools"
)

var paints = screen{color: true}

func TestChangesAreColored(t *testing.T) {
	change := &tools.Call{Kind: tools.Change, Detail: "  same\n- old\n+ new\n! careful\n"}
	if got := paints.detail(change); got != "  same\n\x1b[31m- old\x1b[0m\n\x1b[32m+ new\x1b[0m\n\x1b[1;33m! careful\x1b[0m\n" {
		t.Errorf("%q", got)
	}
	if got := (screen{}).detail(change); got != change.Detail {
		t.Errorf("without color: %q", got)
	}
	if got := paints.detail(&tools.Call{Kind: tools.Command, Detail: "+ x\n"}); got != "\x1b[33m+ x\x1b[0m\n" {
		t.Errorf("a command was taken for a change: %q", got)
	}
	long := &tools.Call{Kind: tools.Change, Detail: strings.Repeat("+ x\n", 25)}
	if got := (screen{}).preview(long); strings.Count(got, "+ x\n") != 20 || !strings.HasSuffix(got, "... 5 more lines\n") {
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
	if got := (screen{}).question(&tools.Call{AlwaysKey: "this"}); got != " Allow?  [y]es / [n]o / [a]lways, for this" {
		t.Errorf("%q", got)
	}
	if got := paints.failure(errors.New("a\x1b[2J")); strings.Contains(got, "\x1b[2J") {
		t.Errorf("escape got through: %q", got)
	}
}

func TestHighlighter(t *testing.T) {
	const code, quiet, bold = "\x1b[36m", "\x1b[2m", "\x1b[1m"
	for _, c := range []struct{ in, want string }{
		{"plain\n", "plain\n"},
		{"use `go test` now\n", "use " + code + "`go test`" + reset + " now\n"},
		{"`a` b", code + "`a`" + reset + " b"},
		{"open `code\nnext\n", "open " + code + "`code" + reset + "\nnext\n"}, // ends with the line
		{"## Title\ntext\n", bold + "## Title" + reset + "\ntext\n"},
		{"#include\n", "#include\n"},
		{"a\n```go\nx := `y`\n\n  z\n```\nb\n", "a\n" + quiet + "```go" + reset + "\n" + code + "x := `y`" + reset + "\n" + code + reset + "\n" + code + "  z" + reset + "\n" + quiet + "```" + reset + "\nb\n"},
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
