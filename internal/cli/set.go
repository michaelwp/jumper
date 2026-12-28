package cli

import (
	"errors"
	"fmt"

	"jumper/internal/settings"
	"jumper/internal/term"
)

// set runs the /set command: without arguments it shows the settings, and with
// a name and a value it changes one, now and for the next runs.
func (a *app) set(args []string) {
	switch len(args) {
	case 0:
		now := a.settings()
		for _, name := range settings.Names {
			a.pair(name, now.Get(name))
		}
		fmt.Fprintf(a.ui.status(), "\n%s\n", confirmLine(a.ui.colors(), a.confirm))
		a.info("Change one with /set <name> <value>, or go back with /set <name> default.\n" +
			"confirm can be ask, edits (no question for file changes here) or never.")
		return
	case 2:
	default:
		a.fail(errors.New("use /set <name> <value>, for example /set confirm edits"))
		return
	}

	// Change what is saved, not what is in use: flags are for one run only.
	path := settingsFile(a.home)
	saved, err := settings.Load(path)
	if err == nil {
		err = saved.Set(args[0], args[1])
	}
	if err == nil {
		err = saved.Save(path)
	}
	if err != nil {
		a.fail(err)
		return
	}
	value := saved.WithDefaults().Get(args[0])
	now := a.settings()
	_ = now.Set(args[0], value) // checked above
	a.use(now)
	fmt.Fprintln(a.ui.status(), a.ui.colors().paint(colorAdded, fmt.Sprintf("%s is now %s (saved)", args[0], term.Clean(value))))
	if args[0] == "confirm" {
		fmt.Fprintln(a.ui.status(), confirmLine(a.ui.colors(), value))
		if keys, err := a.loadAnswers(); err != nil {
			a.fail(err)
		} else if len(keys) > 0 && value != settings.ConfirmNever {
			a.info("Your saved answers still count: %d in this folder. /allowed shows or removes them.", len(keys))
		}
	}
}

// settings returns what is in use, which flags can make differ from the file.
func (a *app) settings() settings.Settings {
	return settings.Settings{
		Confirm: a.confirm, Model: a.agent.Session.Model, Effort: a.agent.Effort,
		MaxSteps: a.agent.MaxSteps, MaxTokens: a.agent.MaxTokens,
	}
}

func (a *app) use(s settings.Settings) {
	a.confirm, a.agent.Session.Model, a.agent.Effort = s.Confirm, s.Model, s.Effort
	a.agent.MaxSteps, a.agent.MaxTokens = s.MaxSteps, s.MaxTokens
}
