package cli

import (
	"strings"
	"time"

	"jumper/internal/agent"
	"jumper/internal/tools"
)

// calm is how long the keyboard must rest before a key can answer a question.
// Someone who is typing a message when the question appears must not answer it.
const calm = 400 * time.Millisecond

// choice is one answer to a question.
type choice struct {
	letter, text string
	color        string
	decision     agent.Decision // when the question is whether a call may run
	fallback     bool           // also chosen by typing something else
}

func choices(call *tools.Call) []choice {
	list := []choice{
		{letter: "y", text: "yes", color: colorAdded, decision: agent.Allow},
		// Anything else that is typed is not a yes, so it allows nothing.
		{letter: "n", text: "no", color: colorRemoved, decision: agent.Deny, fallback: true},
	}
	if call.AlwaysKey != "" {
		what := call.AlwaysKey
		if call.Kind == tools.Command {
			what = "this exact command in this folder" // it is shown above the question
		}
		list = append(list, choice{letter: "a", text: "always, for " + what, color: colorCommand, decision: agent.AllowAlways})
	}
	return list
}

func (o choice) label() string { return "[" + o.letter + "] " + o.text }

// matches reports whether typed is the start of the option's name.
func (o choice) matches(typed string) bool {
	name, _, _ := strings.Cut(o.text, ",")
	return typed != "" && strings.HasPrefix(name, strings.ToLower(typed))
}

// question is the title above the options.
func question(call *tools.Call) string {
	switch call.Kind {
	case tools.Change:
		return "Allow this change?"
	case tools.Read:
		return "Allow this to be read?"
	}
	return "Allow this command?"
}

// menu is a question with the options to choose from.
type menu struct {
	title    string
	options  []choice
	selected int
	typed    string
	since    time.Time
	armed    bool        // the keyboard has rested, so keys are meant for the menu
	unclear  bool        // what is typed matches no option
	answer   chan choice // closed when the user quits instead
}

func newMenu(title string, options []choice) *menu {
	return &menu{title: title, options: options, since: time.Now(), answer: make(chan choice, 1)}
}

// find returns the option that typed means, or -1.
func find(options []choice, typed string) int {
	for i, o := range options {
		if o.matches(typed) {
			return i
		}
	}
	for i, o := range options {
		if o.fallback {
			return i
		}
	}
	return -1
}

// press handles a key and reports whether the user has chosen.
func (m *menu) press(k key) (chosen bool) {
	last := len(m.options) - 1
	switch k.kind {
	case keyEnter:
		return !m.unclear
	case keyUp:
		m.selected = max(m.selected-1, 0)
		m.write("")
	case keyDown:
		m.selected = min(m.selected+1, last)
		m.write("")
	case keyBackspace:
		if r := []rune(m.typed); len(r) > 0 {
			m.write(string(r[:len(r)-1]))
		}
	case keyClearStart, keyWordBack:
		m.write("")
	case keyText:
		m.write(m.typed + strings.NewReplacer("\n", " ", "\t", " ").Replace(k.text))
	}
	return false
}

// write sets the typed answer and selects the option it means.
func (m *menu) write(typed string) {
	m.typed, m.unclear = typed, false
	if typed == "" {
		return
	}
	if i := find(m.options, typed); i >= 0 {
		m.selected = i
	} else {
		m.unclear = true
	}
}

// rows draws the menu, with the line for typing an answer last. The cursor
// goes to the given column of that line.
func (m *menu) rows(s screen) (rows []string, column int) {
	rows = append(rows, s.paint(colorQuestion, " "+m.title+" "))
	for i, o := range m.options {
		mark, code := "  ", o.color
		if i == m.selected {
			mark, code = "❯ ", o.color+";1;7"
		}
		for j, l := range wrap(o.label(), max(s.columns-2, 1)) {
			if j > 0 {
				mark = "  "
			}
			rows = append(rows, s.paint(colorUser, mark)+s.paint(code, l))
		}
	}
	room := max(s.columns-3, 0) // the mark and the cursor
	typed := truncate(m.typed, room)
	line := s.paint(colorUser, "> ") + typed
	if typed == "" {
		line += s.paint(colorQuiet, truncate("arrows or a letter, then Enter", room))
	}
	return append(rows, line), 2 + textWidth(typed)
}
