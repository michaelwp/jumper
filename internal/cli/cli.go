// Package cli is the command line interface: flags, startup and the prompt.
package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/anthropics/anthropic-sdk-go/v2"

	"jumper/internal/agent"
	"jumper/internal/session"
	"jumper/internal/settings"
	"jumper/internal/term"
	"jumper/internal/tools"
)

// app is one run of the program.
type app struct {
	agent  *agent.Agent
	ui     console
	answer *highlighter
	root   string
	home   string // where jumper keeps its own files
	// confirm is when to ask before a call, one of the settings.Confirm values.
	confirm string
	store   session.Store
	model   string          // from the command line, or empty
	resumed bool            // -continue or -resume was given
	tools   json.RawMessage // definitions, as sessions store them
}

// Run starts the program with the given command line arguments.
func Run(args []string) error {
	home, err := homeDir()
	if err != nil {
		return err
	}
	saved, err := settings.Load(settingsFile(home))
	if err != nil {
		return err
	}
	opts, err := parseOptions(args, saved)
	if errors.Is(err, flag.ErrHelp) {
		return nil
	}
	if err != nil {
		return err
	}
	if opts.version {
		fmt.Println("jumper", currentVersion())
		return nil
	}
	terminal := term.IsTerminal(os.Stdin)
	if !terminal && opts.prompt == "" {
		if opts.prompt, err = readPrompt(os.Stdin); err != nil {
			return err
		}
	}
	a, err := newApp(home, opts, newConsole(opts.prompt == "", terminal))
	if err != nil {
		return err
	}
	if opts.prompt != "" {
		return a.turn(opts.prompt)
	}
	return a.repl()
}

func readPrompt(r io.Reader) (string, error) {
	b, err := io.ReadAll(r)
	if err != nil {
		return "", err
	}
	prompt := strings.TrimSpace(string(b))
	if prompt == "" {
		return "", errors.New("the prompt is empty")
	}
	return prompt, nil
}

// homeDir is where jumper keeps its own files. Settings are only read from
// here, never from the project, which could otherwise turn confirmation off.
func homeDir() (string, error) {
	home, err := os.UserHomeDir()
	return filepath.Join(home, ".jumper"), err
}

func settingsFile(home string) string { return filepath.Join(home, "settings.json") }

func newApp(home string, opts options, ui console) (*app, error) {
	store := session.Store{Dir: filepath.Join(home, "sessions")}
	env, saved, err := openSession(store, opts)
	if err != nil {
		return nil, err
	}

	if err := env.Protect(home); err != nil {
		return nil, err
	}
	answer := &highlighter{w: ui.answers(), color: ui.colorAnswers()}
	notify := func(kind agent.Note, text string) { fmt.Fprint(ui.status(), ui.colors().note(kind, text)) }
	a := &app{ui: ui, answer: answer, root: env.Root, home: home, confirm: opts.Confirm, store: store, model: opts.Model, resumed: saved != nil, agent: &agent.Agent{
		Client: anthropic.NewClient(), Tools: env.All(), Effort: opts.Effort,
		MaxTokens: opts.MaxTokens, MaxSteps: opts.MaxSteps,
		Out: answer, Notify: notify, Working: ui.working, Preview: ui.preview, Save: store.Save,
	}}
	a.agent.Approve = a.approve
	if _, err := a.loadAnswers(); err != nil {
		return nil, err
	}
	if a.tools, err = agent.ToolsJSON(a.agent.Tools); err != nil {
		return nil, err
	}

	if saved == nil {
		model := opts.Model
		if model == "" {
			model = opts.defaultModel
		}
		return a, a.newSession(model)
	}
	return a, a.resume(saved)
}

// openSession finds the directory to work in and the session to resume, which
// is nil for a new one.
func openSession(store session.Store, opts options) (*tools.Env, *session.Session, error) {
	if opts.resume != "" {
		saved, err := store.Load(opts.resume)
		if err != nil {
			return nil, nil, err
		}
		env, err := tools.NewEnv(saved.Dir)
		return env, saved, err
	}
	dir, err := os.Getwd()
	if err != nil {
		return nil, nil, err
	}
	env, err := tools.NewEnv(dir)
	if err != nil || !opts.cont {
		return env, nil, err
	}
	saved, err := store.Latest(env.Root)
	return env, saved, err
}

func (a *app) newSession(model string) error {
	system, err := systemPrompt(a.root)
	if err != nil {
		return err
	}
	a.agent.Session = session.New(a.root, model, system, a.tools)
	return nil
}

// approve asks about a call, unless the settings say not to.
func (a *app) approve(ctx context.Context, call *tools.Call) agent.Decision {
	if a.confirm == settings.ConfirmNever || a.confirm == settings.ConfirmEdits && call.AlwaysKey == tools.EditsKey {
		a.ui.preview(call)
		return agent.Allow
	}
	d := a.ui.approve(ctx, call)
	if d == agent.AllowAlways && call.AlwaysKey != "" {
		a.remember(call.AlwaysKey)
	}
	return d
}

// turn runs one message. Ctrl-C stops the turn; outside a turn it quits.
func (a *app) turn(prompt string) error {
	ctx, stop := a.ui.interruptible()
	defer stop()
	a.answer.restart()
	err := a.agent.Turn(ctx, prompt)
	if ctx.Err() != nil {
		return errors.New("interrupted")
	}
	return explain(err)
}

// explain adds advice to API errors the user can act on.
func explain(err error) error {
	var api *anthropic.Error
	if errors.As(err, &api) {
		switch api.StatusCode {
		case 401:
			return fmt.Errorf("the API rejected the credentials: run `ant auth login` or set ANTHROPIC_API_KEY\n%w", err)
		case 429:
			return fmt.Errorf("rate limited; wait a little and try again\n%w", err)
		}
	}
	return err
}
