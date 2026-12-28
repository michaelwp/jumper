package cli

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"jumper/internal/agent"
	"jumper/internal/session"
	"jumper/internal/term"
)

// offerPrevious asks whether to go on with the last session in this directory,
// if there is one. It returns false if the user quits instead.
func (a *app) offerPrevious() (bool, error) {
	previous, err := a.store.Latest(a.root)
	if errors.Is(err, session.ErrNone) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	message, _ := agent.LastExchange(previous.Messages)
	about := ""
	if message != "" {
		about = ": " + truncate(strings.Join(strings.Fields(message), " "), 60)
	}
	a.info("Last session here, %s%s", ago(time.Since(previous.Used)), about)
	picked, ok := a.ui.ask(context.Background(), "Continue the last session?", []choice{
		{letter: "c", text: "continue", color: colorAdded},
		{letter: "n", text: "new session", color: colorCode},
	})
	if !ok {
		return false, nil
	}
	if picked.letter == "c" {
		if err := a.resume(previous); err != nil {
			return false, err
		}
		a.recap()
	}
	return true, nil
}

// resume makes a saved session the current one.
func (a *app) resume(saved *session.Session) error {
	if string(saved.Tools) != string(a.tools) {
		messages, err := agent.StripThinking(saved.Messages)
		if err != nil {
			return err
		}
		saved.Messages, saved.Tools = messages, a.tools
	}
	if a.model != "" {
		saved.Model = a.model
	}
	a.agent.Session = saved
	return nil
}

// recap shows where a resumed session stopped.
func (a *app) recap() {
	message, answer := agent.LastExchange(a.agent.Session.Messages)
	out, s := a.ui.status(), a.ui.colors()
	if message != "" {
		lines := strings.Split(term.Clean(message), "\n")
		for i, l := range lines {
			lines[i] = s.paint(colorUser, l)
		}
		fmt.Fprintf(out, "\n%s%s\n", s.paint(colorUser, "> "), strings.Join(lines, "\n  "))
	}
	if answer != "" {
		fmt.Fprintln(out)
		fmt.Fprintln(&highlighter{w: out, color: s.color}, term.Clean(strings.TrimSpace(answer)))
	}
	fmt.Fprintln(out)
}

// ago says roughly how long ago something was.
func ago(d time.Duration) string {
	count := func(n int, unit string) string {
		if n != 1 {
			unit += "s"
		}
		return fmt.Sprintf("%d %s ago", n, unit)
	}
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return count(int(d.Minutes()), "minute")
	case d < 24*time.Hour:
		return count(int(d.Hours()), "hour")
	}
	return count(int(d.Hours()/24), "day")
}
