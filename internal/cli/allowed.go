package cli

import (
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"jumper/internal/settings"
)

// answersFile holds the "always" answers. Like the settings, they are never
// read from the project.
func answersFile(home string) string { return filepath.Join(home, "allowed.json") }

// loadAnswers makes the saved answers for this project count.
func (a *app) loadAnswers() (keys []string, err error) {
	saved, err := settings.LoadAnswers(answersFile(a.home))
	if err != nil {
		return nil, err
	}
	keys = saved[a.root]
	a.agent.SetAlways(keys)
	return keys, nil
}

// changeAnswers works on the file and not on a copy from the start of the
// program, because another jumper may have changed it since.
func (a *app) changeAnswers(change func(settings.Answers)) error {
	saved, err := settings.LoadAnswers(answersFile(a.home))
	if err != nil {
		return err
	}
	change(saved)
	return saved.Save(answersFile(a.home))
}

// remember saves an "always" answer. It counts for this run even if that fails.
func (a *app) remember(key string) {
	if err := a.changeAnswers(func(s settings.Answers) { s.Add(a.root, key) }); err != nil {
		a.fail(fmt.Errorf("your answer counts only until you quit: %w", err))
		return
	}
	a.info("  Saved: I will not ask this again in this folder. /allowed shows or removes saved answers.")
}

// allowed runs the /allowed command, which shows or removes saved answers.
func (a *app) allowed(args []string) {
	keys, err := a.loadAnswers()
	if err != nil {
		a.fail(err)
		return
	}
	if len(args) == 0 {
		a.listAnswers(keys)
		return
	}
	remove := keys
	if len(args) != 2 || args[0] != "remove" {
		a.fail(errors.New("use /allowed, /allowed remove <number> or /allowed remove all"))
		return
	}
	if args[1] != "all" {
		n, err := strconv.Atoi(args[1])
		if err != nil || n < 1 || n > len(keys) {
			a.fail(fmt.Errorf("there is no saved answer %s; /allowed lists them", args[1]))
			return
		}
		remove = keys[n-1 : n]
	}
	err = a.changeAnswers(func(s settings.Answers) {
		for _, key := range remove {
			s.Remove(a.root, key)
		}
	})
	if err != nil {
		a.fail(err)
		return
	}
	if keys, err = a.loadAnswers(); err != nil {
		a.fail(err)
		return
	}
	a.listAnswers(keys)
}

func (a *app) listAnswers(keys []string) {
	if len(keys) == 0 {
		a.info("No saved answers in this folder. Answer a question with \"always\" to save one.")
		return
	}
	a.info("Always allowed in this folder:")
	for i, key := range keys {
		a.pair(strconv.Itoa(i+1), strings.ReplaceAll(key, "\n", "\n              "))
	}
	a.info("Remove one with /allowed remove <number>, or all with /allowed remove all.")
}
