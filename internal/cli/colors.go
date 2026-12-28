package cli

import (
	"fmt"
	"io"
	"regexp"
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
	colorCode     = "94"   // light blue
	colorHeading  = "1"    // bold
	colorRead     = "36"   // cyan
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
		if command, ok := strings.CutPrefix(l, "$ "); ok && kind == agent.NoteCommand {
			lines[i] = s.paint(code, "$") + " " + s.paint(colorCode, command)
			continue
		}
		lines[i] = s.paint(code, l)
	}
	return "  " + s.paint(code, "·") + " " + strings.Join(lines, "\n    ") + "\n"
}

func (s screen) failure(err error) string {
	return s.paint(colorError, "! ") + s.paint(colorRemoved, strings.ReplaceAll(term.Clean(err.Error()), "\n", "\n  ")) + "\n"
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

const (
	codeIndent   = "    "
	previewLines = 20
)

// detail shows the details of a call. Code stands apart, with space around it:
// new lines are green, removed lines red and all other code light blue.
func (s screen) detail(call *tools.Call) string { return s.block(call, 0) }

// preview is detail for changes that are only shown for information, so it
// leaves out the end of long ones.
func (s screen) preview(call *tools.Call) string { return s.block(call, previewLines) }

func (s screen) block(call *tools.Call, limit int) string {
	if call.Detail == "" {
		return ""
	}
	var warnings, code strings.Builder
	n := 0
	for l := range strings.SplitSeq(strings.TrimSuffix(term.Clean(call.Detail), "\n"), "\n") {
		if strings.HasPrefix(l, "! ") {
			warnings.WriteString("  " + s.paint(colorWarning, l) + "\n")
			continue
		}
		if n++; limit > 0 && n > limit {
			continue
		}
		if call.Kind == tools.Command {
			l = s.paint(colorCode, strings.TrimPrefix(l, "  "))
		} else {
			l = s.paint(changeColor(l), l)
		}
		code.WriteString(strings.TrimRight(codeIndent+l, " ") + "\n")
	}
	if n == 0 {
		return warnings.String()
	}
	if limit > 0 && n > limit {
		code.WriteString(codeIndent + s.paint(colorQuiet, fmt.Sprintf("... %d more lines", n-limit)) + "\n")
	}
	return warnings.String() + "\n" + code.String() + "\n"
}

// changeColor is the color of a line in a list of changes.
func changeColor(line string) string {
	switch {
	case strings.HasPrefix(line, "+"):
		return colorAdded
	case strings.HasPrefix(line, "-"):
		return colorRemoved
	}
	return colorCode
}

// highlighter colors code and headings in an answer while it is written.
// Code blocks get space around them, and changes in a diff block their own
// colors. The text can arrive in any pieces, so it only holds back the start of a line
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
	info    string // the rest of a ``` line, which names the language
	diff    bool   // the block shows changes
	text    bool   // the line before was not empty
	closed  bool   // the line before ended a block
	raw     bool   // backticks on this line are part of the code
	area    area   // what the indented lines here are
	list    bool   // the last line that was not indented was a list item
}

// area is a run of indented lines outside of ``` lines. Code is often written
// like that.
type area int

const (
	areaNone area = iota
	areaCode
	areaDiff
	areaText // such as an indented list
)

var (
	listItem = regexp.MustCompile(`^([-*•]|\d+[.)]) \S`)
	// maybeItem matches the start of a line that is too short to tell a list
	// item from code.
	maybeItem = regexp.MustCompile(`^([-*•+]|\d+[.)]?) ?$`)
)

// indented splits off the spaces before a line, if there are at least two.
func indented(line string) (text string, ok bool) {
	text = strings.TrimLeft(line, " \t")
	space := line[:len(line)-len(text)]
	return text, len(space) >= 2 || strings.Contains(space, "\t")
}

// indentedColor returns the color of an indented line, or nothing if it is not
// code. It has to decide line by line, because the rest is not there yet.
func (h *highlighter) indentedColor(text string, afterText bool) string {
	if h.area == areaNone {
		switch {
		case afterText || h.list || listItem.MatchString(text):
			h.area = areaText
		default:
			h.area = areaCode
		}
	}
	if h.area == areaText {
		return ""
	}
	if strings.HasPrefix(text, "- ") || strings.HasPrefix(text, "+ ") {
		h.area = areaDiff
	}
	if h.area == areaDiff {
		return changeColor(text)
	}
	return colorCode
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
			h.closed, h.inBlock = h.inBlock, !h.inBlock
			h.diff = strings.TrimSpace(h.info) == "diff"
		}
		h.inLine, h.fence, h.inCode, h.raw, h.style = false, false, false, false, ""
		return
	}
	if !h.inLine {
		h.start += string(r)
		if h.undecided(h.start) {
			return
		}
		h.begin(out)
		return
	}
	h.put(out, r)
}

// undecided reports whether more of the line is needed to know what it is.
func (h *highlighter) undecided(start string) bool {
	rest := strings.TrimLeft(start, " \t")
	if rest == "" || rest == "`" || rest == "``" {
		return true
	}
	if h.inBlock {
		return false
	}
	return maybeItem.MatchString(rest) || strings.Trim(start, "#") == "" && len(start) <= 6
}

// begin decides what the line is and writes the part that was held back.
func (h *highlighter) begin(out *strings.Builder) {
	start := h.start
	h.start, h.inLine = "", true
	fence := strings.HasPrefix(strings.TrimLeft(start, " "), "```")
	text := strings.TrimSpace(start) != ""
	if text && (h.closed || fence && !h.inBlock && h.text) {
		out.WriteByte('\n')
	}
	afterText := h.text
	h.text, h.closed = text, false
	line, isIndented := indented(start)
	if text && !isIndented {
		h.area, h.list = areaNone, listItem.MatchString(start)
	}
	switch {
	case fence:
		h.fence, h.info = true, ""
		h.use(out, colorQuiet)
	case h.inBlock && !text:
		return
	case h.inBlock && h.diff:
		out.WriteString(codeIndent)
		h.use(out, changeColor(start))
	case h.inBlock:
		out.WriteString(codeIndent)
		h.use(out, colorCode)
	case text && isIndented:
		if color := h.indentedColor(line, afterText); color != "" {
			h.raw = true
			out.WriteString(codeIndent[2:]) // it has two already
			h.use(out, color)
		}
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
	if h.fence && r != '`' {
		h.info += string(r)
	}
	if r != '`' || h.raw || h.inBlock || h.fence || h.style == colorHeading {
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
