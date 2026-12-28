package tools

import "testing"

func TestDiff(t *testing.T) {
	for _, c := range []struct{ before, after, want string }{
		{"a\nb\nc", "a\nB\nc", "  a\n- b\n+ B\n  c\n"},
		{"a\nc\n", "a\nb\nc\n", "  a\n+ b\n  c\n"},
		{"a\na\n", "a\n", "  a\n- a\n"},
		{"a", "", "- a\n"},
		{"a", "a\n", "- a\n+ a\n"},
		{"x", "y", "- x\n+ y\n"},
	} {
		if got := diff(c.before, c.after); got != c.want {
			t.Errorf("%q to %q: got %q, want %q", c.before, c.after, got, c.want)
		}
	}
}
