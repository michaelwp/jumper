package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"jumper/internal/term"
)

const help = `/new      start a new conversation
/usage    show tokens used since launch
/welcome  show the welcome screen again
/exit     quit (the session is saved)
Ctrl-C    stop the current turn, or quit at the prompt

In the frame: Up and Down go through earlier messages, Alt-Enter starts a
new line, and Ctrl-L draws the screen again.`

// repl reads messages and commands until the user quits.
func (a *app) repl() error {
	if err := a.ui.open(); err != nil {
		return err
	}
	defer a.ui.close()
	a.welcome()
	s := a.agent.Session
	fmt.Fprintf(a.ui.status(), "%s in %s · session %s · /help for commands\n", term.Clean(s.Model), term.Clean(a.root), s.ID)
	for {
		line, ok := a.ui.prompt()
		if !ok {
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
				fmt.Fprintln(a.ui.status(), "! "+term.Clean(err.Error()))
			}
		}
	}
}

func (a *app) welcome() {
	signedIn := os.Getenv("ANTHROPIC_API_KEY") != "" || os.Getenv("ANTHROPIC_AUTH_TOKEN") != "" || hasProfile()
	a.ui.welcome(signedIn, a.asks)
}

// hasProfile reports whether `ant auth login` has saved something. It is only a
// hint for the welcome text; the SDK finds the actual credentials.
func hasProfile() bool {
	home, err := os.UserHomeDir()
	if err != nil {
		return false
	}
	files, err := os.ReadDir(filepath.Join(home, ".config", "anthropic", "credentials"))
	return err == nil && len(files) > 0
}

// isCommand tells commands from messages that start with a path.
func isCommand(line string) bool {
	return strings.HasPrefix(line, "/") && !strings.ContainsAny(line[1:], "/ \n")
}

func (a *app) command(name string) (quit bool, err error) {
	switch name {
	case "/exit", "/quit":
		return true, nil
	case "/welcome":
		a.welcome()
	case "/help":
		fmt.Fprintln(a.ui.status(), help)
	case "/usage":
		u := a.agent.Usage
		fmt.Fprintf(a.ui.status(), "input %d · cache read %d · cache write %d · output %d\n", u.Input, u.CacheRead, u.CacheWrite, u.Output)
	case "/new":
		if err := a.newSession(a.agent.Session.Model); err != nil {
			return false, err
		}
		fmt.Fprintln(a.ui.status(), "new session", a.agent.Session.ID)
	default:
		fmt.Fprintf(a.ui.status(), "unknown command %s; try /help\n", name)
	}
	return false, nil
}
