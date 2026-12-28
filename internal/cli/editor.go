package cli

import (
	"slices"
	"unicode"
)

// editor holds the message being typed.
type editor struct {
	text    []rune
	pos     int // of the cursor
	history [][]rune
	recall  int    // how far back in the history, 0 for the new message
	draft   []rune // the new message while looking at the history
}

func (e *editor) set(text []rune) { e.text, e.pos = slices.Clone(text), len(text) }

func (e *editor) insert(s string) {
	r := []rune(s)
	e.text = slices.Insert(e.text, e.pos, r...)
	e.pos += len(r)
}

// take returns the message and starts a new one.
func (e *editor) take() string {
	s := string(e.text)
	if s != "" && (len(e.history) == 0 || !slices.Equal(e.history[len(e.history)-1], e.text)) {
		e.history = append(e.history, e.text)
	}
	e.text, e.pos, e.recall, e.draft = nil, 0, 0, nil
	return s
}

func (e *editor) look(back int) {
	to := e.recall + back
	if to < 0 || to > len(e.history) {
		return
	}
	if e.recall == 0 {
		e.draft = e.text
	}
	e.recall = to
	if to == 0 {
		e.set(e.draft)
		return
	}
	e.set(e.history[len(e.history)-to])
}

func (e *editor) cut(from, to int) {
	from, to = max(from, 0), min(to, len(e.text))
	e.text = slices.Concat(e.text[:from], e.text[to:]) // the history may share e.text
	e.pos = from
}

func (e *editor) apply(k key) {
	switch k.kind {
	case keyText:
		e.insert(k.text)
	case keyBackspace:
		if e.pos > 0 {
			e.cut(e.pos-1, e.pos)
		}
	case keyDelete:
		e.cut(e.pos, e.pos+1)
	case keyLeft:
		e.pos = max(e.pos-1, 0)
	case keyRight:
		e.pos = min(e.pos+1, len(e.text))
	case keyHome:
		e.pos = 0
	case keyEnd:
		e.pos = len(e.text)
	case keyUp:
		e.look(1)
	case keyDown:
		e.look(-1)
	case keyClearStart:
		e.cut(0, e.pos)
	case keyClearEnd:
		e.cut(e.pos, len(e.text))
	case keyWordBack:
		i := e.pos
		for i > 0 && unicode.IsSpace(e.text[i-1]) {
			i--
		}
		for i > 0 && !unicode.IsSpace(e.text[i-1]) {
			i--
		}
		e.cut(i, e.pos)
	}
}

// layout splits the message into rows and says where the cursor is.
func (e *editor) layout(columns int) (rows []string, row, column int) {
	line, used := "", 0
	for i := 0; ; i++ {
		cell, n := "", 0
		if i < len(e.text) {
			switch r := e.text[i]; r {
			case '\n':
			case '\t':
				cell, n = "    ", 4
			default:
				cell, n = string(r), runeWidth(r)
			}
		}
		// The cursor needs a column too, so a full row wraps before it.
		if used+max(n, 1) > columns {
			rows = append(rows, line)
			line, used = "", 0
		}
		if i == e.pos {
			row, column = len(rows), used
		}
		if i == len(e.text) {
			return append(rows, line), row, column
		}
		if e.text[i] == '\n' {
			rows = append(rows, line)
			line, used = "", 0
			continue
		}
		line += cell
		used += n
	}
}
