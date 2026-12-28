package cli

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"jumper/internal/agent"
	"jumper/internal/term"
	"jumper/internal/tools"
)

// ui reads from the terminal. lines is nil when there is no terminal.
type ui struct {
	lines <-chan string
	out   io.Writer
}

func readLines(r io.Reader) <-chan string {
	ch := make(chan string, 4096)
	go func() {
		defer close(ch)
		br := bufio.NewReader(r)
		for {
			s, err := br.ReadString('\n')
			if s != "" {
				ch <- strings.TrimRight(s, "\r\n")
			}
			if err != nil {
				return
			}
		}
	}()
	return ch
}

// prompt returns the next message. Lines that arrive together, as in a paste,
// make one message.
func (u *ui) prompt() (string, bool) {
	fmt.Fprint(u.out, "\n> ")
	s, ok := <-u.lines
	if !ok {
		return "", false
	}
	for {
		select {
		case more, ok := <-u.lines:
			if !ok {
				return strings.TrimSpace(s), true
			}
			s += "\n" + more
		case <-time.After(30 * time.Millisecond):
			return strings.TrimSpace(s), true
		}
	}
}

func (u *ui) approve(ctx context.Context, call *tools.Call) agent.Decision {
	if u.lines == nil {
		return agent.Deny // nobody to ask
	}
	// Throw away what was typed before the question, so it cannot answer it.
	for drained := false; !drained; {
		select {
		case _, ok := <-u.lines:
			if !ok {
				return agent.Deny
			}
		default:
			drained = true
		}
	}
	if call.Detail != "" {
		fmt.Fprint(u.out, term.Clean(call.Detail))
	}
	options := "[y]es / [n]o"
	if call.AlwaysKey != "" {
		what, _, multi := strings.Cut(call.AlwaysKey, "\n")
		if multi {
			what += " ..."
		}
		options += " / [a]lways, for " + term.Clean(what)
	}
	for {
		fmt.Fprintf(u.out, "  Allow? %s: ", options)
		select {
		case <-ctx.Done():
			return agent.Deny
		case s, ok := <-u.lines:
			if !ok {
				return agent.Deny
			}
			switch strings.ToLower(strings.TrimSpace(s)) {
			case "y", "yes":
				return agent.Allow
			case "n", "no":
				return agent.Deny
			case "a", "always":
				if call.AlwaysKey != "" {
					return agent.AllowAlways
				}
			}
		}
	}
}
