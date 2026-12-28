package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"jumper/internal/term"
)

var help = [][2]string{
	{"/new", "start a new conversation"},
	{"/set", "show the settings, or change and save one: /set confirm edits"},
	{"/allowed", "show what you always allow in this folder, or remove it: /allowed remove 1"},
	{"/usage", "show tokens used since launch"},
	{"/welcome", "show the welcome screen again"},
	{"/exit", "quit (the session is saved)"},
	{"Ctrl-C", "stop the current turn, or quit at the prompt"},
}

const frameHelp = "In the frame: Up and Down go through earlier messages, Alt-Enter starts a new line, and Ctrl-L draws the screen again."

func (a *app) help() {
	for _, h := range help {
		a.pair(h[0], h[1])
	}
	a.info("\n%s", frameHelp)
}

// info shows a message from jumper itself, less bright than the answers.
func (a *app) info(format string, args ...any) {
	lines := strings.Split(term.Clean(fmt.Sprintf(format, args...)), "\n")
	for i, l := range lines {
		lines[i] = a.ui.colors().paint(colorQuiet, l)
	}
	fmt.Fprintln(a.ui.status(), strings.Join(lines, "\n"))
}

// pair shows a name and what it is.
func (a *app) pair(name, text string) {
	fmt.Fprintf(a.ui.status(), "  %s  %s\n", a.ui.colors().paint(colorCode, fmt.Sprintf("%-10s", name)), term.Clean(text))
}

func (a *app) fail(err error) { fmt.Fprint(a.ui.status(), a.ui.colors().failure(err)) }

// repl reads messages and commands until the user quits.
func (a *app) repl() error {
	if err := a.ui.open(); err != nil {
		return err
	}
	defer a.ui.close()
	a.welcome()
	if a.resumed {
		a.recap()
	} else if ok, err := a.offerPrevious(); err != nil || !ok {
		return err
	}
	s := a.agent.Session
	a.info("%s in %s · session %s · /help for commands", s.Model, a.root, s.ID)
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
				a.fail(err)
			}
		}
	}
}

func (a *app) welcome() {
	signedIn := os.Getenv("ANTHROPIC_API_KEY") != "" || os.Getenv("ANTHROPIC_AUTH_TOKEN") != "" || hasProfile()
	a.ui.welcome(signedIn, a.confirm)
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
	name, _, more := strings.Cut(line, " ")
	return strings.HasPrefix(line, "/") && !strings.ContainsAny(line[1:], "/\n") && (!more || name == "/set" || name == "/allowed")
}

func (a *app) command(line string) (quit bool, err error) {
	name, args, _ := strings.Cut(line, " ")
	switch name {
	case "/exit", "/quit":
		return true, nil
	case "/welcome":
		a.welcome()
	case "/help":
		a.help()
	case "/set":
		a.set(strings.Fields(args))
	case "/allowed":
		a.allowed(strings.Fields(args))
	case "/usage":
		u := a.agent.Usage
		a.info("input %d · cache read %d · cache write %d · output %d", u.Input, u.CacheRead, u.CacheWrite, u.Output)
	case "/new":
		if err := a.newSession(a.agent.Session.Model); err != nil {
			return false, err
		}
		a.info("new session %s", a.agent.Session.ID)
	default:
		a.fail(fmt.Errorf("unknown command %s; try /help", name))
	}
	return false, nil
}
