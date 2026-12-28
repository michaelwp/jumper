package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	"jumper/internal/agent"
	"jumper/internal/term"
	"jumper/internal/tools"
)

// console is how the program talks to the user. box draws a frame around
// everything; plain only writes lines, for scripts and simple terminals.
type console interface {
	open() error
	close()
	prompt() (string, bool) // the next message, or false to quit
	approve(ctx context.Context, call *tools.Call) agent.Decision
	preview(call *tools.Call) // show a change that needs no question
	working(label string)     // see agent.Agent.Working
	welcome(signedIn, asks bool)
	// interruptible returns a context that ends when the user presses Ctrl-C.
	interruptible() (context.Context, context.CancelFunc)
	answers() io.Writer // for what the model says
	status() io.Writer  // for everything else
}

// newConsole picks a console for the terminal at hand.
func newConsole(interactive, terminal bool) console {
	columns, rows := term.Size(os.Stderr)
	color := term.Color(os.Stderr)
	if interactive && terminal && color && columns >= boxColumns && rows >= boxRows {
		b := newBox(os.Stdin, os.Stderr, func() (int, int) { return term.Size(os.Stderr) })
		if !term.IsTerminal(os.Stdout) {
			b.answerTo = os.Stdout
		}
		b.raw = func() (func(), error) { return term.Raw(os.Stdin) }
		return b
	}

	p := &plain{out: os.Stderr, answer: os.Stdout, screen: screen{columns, rows, color}}
	if terminal {
		p.lines = readLines(os.Stdin)
	}
	// The animation needs a terminal. Standard output only goes through it when
	// it is a terminal too, not when it is sent to a file.
	if color {
		p.progress = newProgress(os.Stderr, func() int { c, _ := term.Size(os.Stderr); return c })
		p.out = p.progress.writer(os.Stderr)
		if term.IsTerminal(os.Stdout) {
			p.answer = p.progress.writer(os.Stdout)
		}
	}
	return p
}

// question is the text that asks for approval of a call.
func question(call *tools.Call) string {
	q := "Allow? [y]es / [n]o"
	if call.AlwaysKey != "" {
		what, _, multi := strings.Cut(call.AlwaysKey, "\n")
		if multi {
			what += " ..."
		}
		q += " / [a]lways, for " + term.Clean(what)
	}
	return q
}

// decision reads an answer to question. It is false when the answer makes no sense.
func decision(call *tools.Call, answer string) (agent.Decision, bool) {
	switch strings.ToLower(strings.TrimSpace(answer)) {
	case "y", "yes":
		return agent.Allow, true
	case "n", "no":
		return agent.Deny, true
	case "a", "always":
		return agent.AllowAlways, call.AlwaysKey != ""
	}
	return agent.Deny, false
}

// colorDetail colors the details of a call: removed lines are red, new lines
// green and warnings yellow.
func colorDetail(s screen, detail string) string {
	lines := strings.Split(term.Clean(detail), "\n")
	for i, l := range lines {
		switch {
		case strings.HasPrefix(l, "+ "):
			lines[i] = s.paint("32", l)
		case strings.HasPrefix(l, "- "):
			lines[i] = s.paint("31", l)
		case strings.HasPrefix(l, "! "):
			lines[i] = s.paint("1;33", l)
		}
	}
	return strings.Join(lines, "\n")
}

const previewLines = 20

// shortDetail is colorDetail for changes that are only shown for information.
func shortDetail(s screen, detail string) string {
	lines := strings.SplitAfter(detail, "\n")
	if len(lines) > previewLines+1 { // the last one is empty
		more := len(lines) - 1 - previewLines
		detail = strings.Join(lines[:previewLines], "") + fmt.Sprintf("  ... %d more lines\n", more)
	}
	return colorDetail(s, detail)
}
