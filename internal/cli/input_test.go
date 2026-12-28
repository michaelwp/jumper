package cli

import (
	"slices"
	"strings"
	"testing"
)

func TestKeysInPieces(t *testing.T) {
	in := "é宽\x1b[A\x1bOB\x1b[3~\x1b\r\x1b[200~a\rb\x1b[31mc\x1b[201~\x1b[1;5C\x03"
	want := []key{
		{keyText, "é"}, {keyText, "宽"}, {kind: keyUp}, {kind: keyDown}, {kind: keyDelete},
		{keyText, "\n"}, {keyText, "a\nb\uFFFD[31mc"}, {kind: keyInterrupt},
	}
	var whole, pieces keyReader
	if got := whole.feed([]byte(in)); !slices.Equal(got, want) {
		t.Errorf("got %q", got)
	}
	var got []key
	for _, b := range []byte(in) {
		got = append(got, pieces.feed([]byte{b})...)
	}
	if !slices.Equal(got, want) {
		t.Errorf("in pieces got %q", got)
	}
}

func TestEditor(t *testing.T) {
	var e editor
	press := func(keys string) string {
		var r keyReader
		for _, k := range r.feed([]byte(keys)) {
			e.apply(k)
		}
		s := string(e.text)
		return s[:len(string(e.text[:e.pos]))] + "|" + s[len(string(e.text[:e.pos])):]
	}
	for _, c := range []struct{ keys, want string }{
		{"one two  three", "one two  three|"}, {"\x17", "one two  |"}, {"\x17", "one |"},
		{"\x1b[D\x1b[D\x7f", "o|e "}, {"\x1b[3~", "o| "}, {"\x0b", "o|"}, {"\x15", "|"}, {"\x7f\x1b[D\x1b[C\x1b[3~", "|"},
	} {
		if got := press(c.keys); got != c.want {
			t.Errorf("%q gave %q, want %q", c.keys, got, c.want)
		}
	}
	for _, s := range []string{"first", "second"} {
		press(s)
		e.take()
	}
	press("new")
	for _, c := range []struct{ keys, want string }{
		{"\x1b[A", "second|"}, {"\x1b[A", "first|"}, {"\x1b[A", "first|"}, {"!\x7f\x7f", "firs|"},
		{"\x1b[B", "second|"}, {"\x1b[B", "new|"}, {"\x1b[B", "new|"}, {"\x1b[A\x1b[A", "first|"},
	} {
		if got := press(c.keys); got != c.want {
			t.Errorf("history: %q gave %q, want %q", c.keys, got, c.want)
		}
	}
}

func TestEditorLayout(t *testing.T) {
	for _, c := range []struct {
		text        string
		pos         int
		rows        string
		row, column int
	}{
		{"", 0, "", 0, 0}, {"abc", 1, "abc", 0, 1}, {"abcde", 5, "abcde|", 1, 0},
		{"abcdef", 6, "abcde|f", 1, 1}, {"ab\n", 3, "ab|", 1, 0}, {"宽宽宽", 3, "宽宽|宽", 1, 2}, {"\tab", 3, "    a|b", 1, 1},
	} {
		e := editor{text: []rune(c.text), pos: c.pos}
		rows, row, column := e.layout(5)
		if strings.Join(rows, "|") != c.rows || row != c.row || column != c.column {
			t.Errorf("%q: %q, cursor %d,%d", c.text, rows, row, column)
		}
	}
}

func TestWrap(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"", ""}, {"one two", "one |two"}, {"abcdefgh", "abcde|fgh"}, {"    abcdef", "    a|bcdef"},
		{"ab   cd", "ab   |cd"}, {"宽宽宽", "宽宽|宽"},
		{"\x1b[31mone two\x1b[0m", "\x1b[31mone \x1b[0m|\x1b[31mtwo\x1b[0m"}, // the color goes on
	} {
		if got := strings.Join(wrap(c.in, 5), "|"); got != c.want {
			t.Errorf("%q: %q", c.in, got)
		}
	}
}

func TestChangesAreColored(t *testing.T) {
	s := screen{color: true}
	in := "  same\n- old\n+ new\n! careful\n"
	if got := colorDetail(s, in); got != "  same\n\x1b[31m- old\x1b[0m\n\x1b[32m+ new\x1b[0m\n\x1b[1;33m! careful\x1b[0m\n" {
		t.Errorf("%q", got)
	}
	if got := colorDetail(screen{}, in); got != in {
		t.Errorf("without color: %q", got)
	}
	if got := shortDetail(screen{}, strings.Repeat("+ x\n", 25)); strings.Count(got, "+ x\n") != 20 || !strings.HasSuffix(got, "... 5 more lines\n") {
		t.Errorf("%q", got)
	}
	if got := shortDetail(screen{}, strings.Repeat("+ x\n", 20)); strings.Contains(got, "more") {
		t.Errorf("%q", got)
	}
}
