package cli

import (
	"fmt"
	"io"
	"strings"

	"jumper/internal/agent"
	"jumper/internal/term"
	"jumper/internal/tools"
)

// One color for each kind of text. These are the terminal's own colors, so
// they follow its theme.
const (
	reset         = "\x1b[0m"
	colorFrame    = "90"   // gray
	colorUser     = "1;36" // bold cyan
	colorCode     = "36"   // cyan
	colorHeading  = "1"    // bold
	colorRead     = "94"   // blue
	colorChange   = "35"   // magenta
	colorCommand  = "33"   // yellow
	colorAdded    = "32"   // green
	colorRemoved  = "31"   // red
	colorError    = "1;31"
	colorWarning  = "1;33"
	colorQuestion = "1;30;43" // black on yellow
	colorQuiet    = "2"       // dim
	colorFlea     = "33"
)

// screen says what the terminal can show.
type screen struct {
	columns, rows int // 0 when the output is not a terminal
	color         bool
}

func (s screen) paint(code, text string) string {
	if !s.color || text == "" {
		return text
	}
	return "\x1b[" + code + "m" + text + reset
}

// note formats a message from the agent.
func (s screen) note(kind agent.Note, text string) string {
	code := map[agent.Note]string{
		agent.NoteInfo: colorQuiet, agent.NoteProgress: colorQuiet, agent.NoteError: colorError,
		agent.NoteRead: colorRead, agent.NoteChange: colorChange, agent.NoteCommand: colorCommand,
	}[kind]
	lines := strings.Split(text, "\n")
	for i, l := range lines {
		lines[i] = s.paint(code, l)
	}
	return "  " + s.paint(code, "·") + " " + strings.Join(lines, "\n    ") + "\n"
}

func (s screen) failure(err error) string {
	return s.paint(colorError, "! ") + s.paint(colorRemoved, strings.ReplaceAll(term.Clean(err.Error()), "\n", "\n  ")) + "\n"
}

// question is the text that asks for approval of a call.
func (s screen) question(call *tools.Call) string {
	q := s.paint(colorQuestion, " Allow? ") + " " + s.paint(colorAdded, "[y]es") + " / " + s.paint(colorRemoved, "[n]o")
	if call.AlwaysKey != "" {
		what, _, multi := strings.Cut(call.AlwaysKey, "\n")
		if multi {
			what += " ..."
		}
		q += " / " + s.paint(colorCommand, "[a]lways") + ", for " + term.Clean(what)
	}
	return q
}

func (s screen) decision(d agent.Decision) string {
	switch d {
	case agent.Allow:
		return s.paint(colorAdded, "yes")
	case agent.AllowAlways:
		return s.paint(colorCommand, "always")
	}
	return s.paint(colorRemoved, "no")
}

// detail colors the details of a call: removed lines are red, new lines green,
// warnings yellow, and a command has the color of commands.
func (s screen) detail(call *tools.Call) string { return s.details(call.Kind, call.Detail) }

func (s screen) details(kind tools.Kind, text string) string {
	lines := strings.Split(term.Clean(text), "\n")
	for i, l := range lines {
		switch {
		case strings.HasPrefix(l, "! "):
			lines[i] = s.paint(colorWarning, l)
		case kind == tools.Command:
			lines[i] = s.paint(colorCommand, l)
		case strings.HasPrefix(l, "+ "):
			lines[i] = s.paint(colorAdded, l)
		case strings.HasPrefix(l, "- "):
			lines[i] = s.paint(colorRemoved, l)
		}
	}
	return strings.Join(lines, "\n")
}

const previewLines = 20

// preview is detail for changes that are only shown for information.
func (s screen) preview(call *tools.Call) string {
	text := call.Detail
	lines := strings.SplitAfter(text, "\n")
	if len(lines) > previewLines+1 { // the last one is empty
		more := len(lines) - 1 - previewLines
		text = strings.Join(lines[:previewLines], "") + fmt.Sprintf("  ... %d more lines\n", more)
	}
	return s.details(call.Kind, text)
}

// highlighter colors code and headings in an answer while it is written. The
// text can arrive in any pieces, so it only holds back the start of a line
// until it is clear what the line is.
type highlighter struct {
	w     io.Writer
	color bool

	start   string // the held back start of the line
	inLine  bool   // past the start of the line
	inBlock bool   // between ``` lines
	fence   bool   // this line is a ``` line
	inCode  bool   // between single backticks
	style   string // in use on this line
}

func (h *highlighter) Write(p []byte) (int, error) {
	if !h.color {
		return h.w.Write(p)
	}
	var out strings.Builder
	for _, r := range string(p) {
		h.add(&out, r)
	}
	if out.Len() > 0 {
		if _, err := io.WriteString(h.w, out.String()); err != nil {
			return 0, err
		}
	}
	return len(p), nil
}

func (h *highlighter) add(out *strings.Builder, r rune) {
	if r == '\n' {
		if !h.inLine {
			h.begin(out)
		}
		if h.style != "" {
			out.WriteString(reset)
		}
		out.WriteByte('\n')
		if h.fence {
			h.inBlock = !h.inBlock
		}
		h.inLine, h.fence, h.inCode, h.style = false, false, false, ""
		return
	}
	if !h.inLine {
		h.start += string(r)
		if undecided(h.start) {
			return
		}
		h.begin(out)
		return
	}
	h.put(out, r)
}

// undecided reports whether a line that starts like this could still become a
// ``` line or a heading.
func undecided(start string) bool {
	rest := strings.TrimLeft(start, " ")
	return rest == "" || rest == "`" || rest == "``" || strings.Trim(start, "#") == "" && len(start) <= 6
}

// begin decides what the line is and writes the part that was held back.
func (h *highlighter) begin(out *strings.Builder) {
	start := h.start
	h.start, h.inLine = "", true
	switch {
	case strings.HasPrefix(strings.TrimLeft(start, " "), "```"):
		h.fence = true
		h.use(out, colorQuiet)
	case h.inBlock:
		h.use(out, colorCode)
	case strings.HasPrefix(start, "#") && strings.HasSuffix(start, "# "):
		h.use(out, colorHeading)
	}
	for _, r := range start {
		h.put(out, r)
	}
}

func (h *highlighter) use(out *strings.Builder, code string) {
	h.style = code
	out.WriteString("\x1b[" + code + "m")
}

func (h *highlighter) put(out *strings.Builder, r rune) {
	if r != '`' || h.inBlock || h.fence || h.style == colorHeading {
		out.WriteRune(r)
		return
	}
	if h.inCode {
		out.WriteString("`" + reset)
		h.style = ""
	} else {
		h.use(out, colorCode)
		out.WriteString("`")
	}
	h.inCode = !h.inCode
}

// restart forgets an unfinished block of an earlier answer.
func (h *highlighter) restart() { *h = highlighter{w: h.w, color: h.color} }
