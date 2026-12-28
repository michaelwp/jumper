package cli

import (
	"fmt"
	"strings"

	"jumper/internal/term"
)

const help = `/new    start a new conversation
/usage  show tokens used since launch
/exit   quit (the session is saved)
Ctrl-C  stop the current turn, or quit at the prompt`

// repl reads messages and commands until the user quits.
func (a *app) repl() error {
	s := a.agent.Session
	fmt.Fprintf(a.ui.out, "%s in %s · session %s · /help for commands\n", s.Model, a.root, s.ID)
	for {
		line, ok := a.ui.prompt()
		if !ok {
			fmt.Fprintln(a.ui.out)
			return nil
		}
		switch {
		case line == "":
		case isCommand(line):
			quit, err := a.command(line)
			if quit || err != nil {
				return err
			}
		default:
			if err := a.turn(line); err != nil {
				fmt.Fprintln(a.ui.out, "!", term.Clean(err.Error()))
			}
		}
	}
}

// isCommand tells commands from messages that start with a path.
func isCommand(line string) bool {
	return strings.HasPrefix(line, "/") && !strings.ContainsAny(line[1:], "/ \n")
}

func (a *app) command(name string) (quit bool, err error) {
	switch name {
	case "/exit", "/quit":
		return true, nil
	case "/help":
		fmt.Fprintln(a.ui.out, help)
	case "/usage":
		u := a.agent.Usage
		fmt.Fprintf(a.ui.out, "input %d · cache read %d · cache write %d · output %d\n", u.Input, u.CacheRead, u.CacheWrite, u.Output)
	case "/new":
		if err := a.newSession(a.agent.Session.Model); err != nil {
			return false, err
		}
		fmt.Fprintln(a.ui.out, "new session", a.agent.Session.ID)
	default:
		fmt.Fprintf(a.ui.out, "unknown command %s; try /help\n", name)
	}
	return false, nil
}
