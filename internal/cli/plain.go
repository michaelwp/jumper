package cli

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"time"

	"jumper/internal/agent"
	"jumper/internal/tools"
)

// plain is a console that only writes lines. lines is nil when there is no
// terminal to read from.
type plain struct {
	lines       <-chan string
	out         io.Writer
	answer      io.Writer
	answerColor bool
	screen      screen
	progress    *progress // nil without animation
}

func (u *plain) open() error        { return nil }
func (u *plain) close()             {}
func (u *plain) answers() io.Writer { return u.answer }
func (u *plain) colorAnswers() bool { return u.answerColor }
func (u *plain) status() io.Writer  { return u.out }
func (u *plain) colors() screen     { return u.screen }

func (u *plain) working(label string) {
	if u.progress != nil {
		u.progress.show(label)
	}
}

func (u *plain) welcome(signedIn bool, confirm string) {
	welcome(u.out, u.screen, signedIn, confirm, nil)
}

func (u *plain) interruptible() (context.Context, context.CancelFunc) {
	return signal.NotifyContext(context.Background(), os.Interrupt)
}

func (u *plain) preview(call *tools.Call) { fmt.Fprint(u.out, u.screen.preview(call)) }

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
func (u *plain) prompt() (string, bool) {
	fmt.Fprint(u.out, "\n"+u.screen.paint(colorUser, "> "))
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

func (u *plain) approve(ctx context.Context, call *tools.Call) agent.Decision {
	if u.lines == nil {
		return agent.Deny // nobody to ask
	}
	fmt.Fprint(u.out, u.screen.detail(call))
	if picked, ok := u.ask(ctx, question(call), choices(call)); ok {
		return picked.decision
	}
	return agent.Deny
}

func (u *plain) ask(ctx context.Context, title string, options []choice) (choice, bool) {
	// Throw away what was typed before the question, so it cannot answer it.
	for drained := false; !drained; {
		select {
		case _, ok := <-u.lines:
			if !ok {
				return choice{}, false
			}
		default:
			drained = true
		}
	}
	fmt.Fprintf(u.out, "  %s\n", u.screen.paint(colorQuestion, title))
	for _, o := range options {
		fmt.Fprintf(u.out, "    %s\n", u.screen.paint(o.color, o.label()))
	}
	for {
		fmt.Fprint(u.out, "  Type a letter and press Enter: ")
		select {
		case <-ctx.Done():
			return choice{}, false
		case s, ok := <-u.lines:
			if !ok {
				return choice{}, false
			}
			for _, o := range options {
				if o.matches(strings.TrimSpace(s)) {
					return o, true
				}
			}
		}
	}
}
