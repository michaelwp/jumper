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
	"os/signal"
	"path/filepath"
	"strings"

	"github.com/anthropics/anthropic-sdk-go/v2"

	"jumper/internal/agent"
	"jumper/internal/session"
	"jumper/internal/term"
	"jumper/internal/tools"
)

// app is one run of the program.
type app struct {
	agent *agent.Agent
	ui    *ui
	root  string
	home  string          // where jumper keeps its own files
	asks  bool            // whether the user approves changes and commands
	tools json.RawMessage // definitions, as sessions store them
}

// Run starts the program with the given command line arguments.
func Run(args []string) error {
	opts, err := parseOptions(args)
	if errors.Is(err, flag.ErrHelp) {
		return nil
	}
	if err != nil {
		return err
	}
	terminal := term.IsTerminal(os.Stdin)
	if !terminal && opts.prompt == "" {
		if opts.prompt, err = readPrompt(os.Stdin); err != nil {
			return err
		}
	}
	a, err := newApp(opts, terminal)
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

func newApp(opts options, terminal bool) (*app, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	home = filepath.Join(home, ".jumper")
	store := session.Store{Dir: filepath.Join(home, "sessions")}
	env, saved, err := openSession(store, opts)
	if err != nil {
		return nil, err
	}

	// The animation needs a terminal. Standard output only goes through it when
	// it is a terminal too, not when it is sent to a file.
	var stdout, stderr io.Writer = os.Stdout, os.Stderr
	var working func(string)
	if term.Color(os.Stderr) {
		p := newProgress(os.Stderr, func() int { c, _ := term.Size(os.Stderr); return c })
		working, stderr = p.show, p.writer(os.Stderr)
		if term.IsTerminal(os.Stdout) {
			stdout = p.writer(os.Stdout)
		}
	}
	ui := &ui{out: stderr}
	if terminal {
		ui.lines = readLines(os.Stdin)
	}
	approve := ui.approve
	if opts.yes {
		approve = func(context.Context, *tools.Call) agent.Decision { return agent.Allow }
	}
	a := &app{ui: ui, root: env.Root, home: home, asks: !opts.yes, agent: &agent.Agent{
		Client: anthropic.NewClient(), Tools: env.All(), Effort: opts.effort,
		MaxTokens: opts.maxTokens, MaxSteps: opts.maxSteps,
		Out: stdout, Status: stderr, Working: working, Approve: approve, Save: store.Save,
	}}
	if a.tools, err = agent.ToolsJSON(a.agent.Tools); err != nil {
		return nil, err
	}

	if saved == nil {
		model := opts.model
		if model == "" {
			model = defaultModel
		}
		return a, a.newSession(model)
	}
	if string(saved.Tools) != string(a.tools) {
		if saved.Messages, err = agent.StripThinking(saved.Messages); err != nil {
			return nil, err
		}
		saved.Tools = a.tools
	}
	if opts.model != "" {
		saved.Model = opts.model
	}
	a.agent.Session = saved
	return a, nil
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

// turn runs one message. Ctrl-C stops the turn; outside a turn it quits.
func (a *app) turn(prompt string) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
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
