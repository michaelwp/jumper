package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"
)

const (
	defaultTimeout = 120
	maxTimeout     = 600
)

func (e *Env) bash() Tool {
	req := []string{"command"}
	return Tool{
		Name: "bash",
		Description: "Run a command with bash in the working directory and return its combined output and exit code. " +
			"Each call starts a new shell, so cd and variables do not carry over. There is no terminal input. " +
			"Processes the command leaves running are stopped when it returns.",
		Properties: map[string]any{
			"command":         str("The command to run"),
			"timeout_seconds": integer("Time limit, up to 600. Default 120"),
		},
		Required: req,
		Plan: func(raw json.RawMessage) (*Call, error) {
			var in struct {
				Command string `json:"command"`
				Timeout int    `json:"timeout_seconds"`
			}
			if err := decode(raw, req, &in); err != nil {
				return nil, err
			}
			if strings.TrimSpace(in.Command) == "" {
				return nil, errors.New("the command is empty")
			}
			if in.Timeout < 0 || in.Timeout > maxTimeout {
				return nil, fmt.Errorf("timeout_seconds must be between 1 and %d", maxTimeout)
			}
			if in.Timeout == 0 {
				in.Timeout = defaultTimeout
			}
			summary, detail := "$ "+in.Command, ""
			if n := strings.Count(strings.TrimSpace(in.Command), "\n"); n > 0 {
				summary = fmt.Sprintf("run %d lines in bash", n+1)
				detail = prefixLines("  ", in.Command)
			}
			return &Call{
				Summary:   summary,
				Kind:      Command,
				Detail:    detail,
				Ask:       true,
				AlwaysKey: "this exact command: " + in.Command,
				Run: func(ctx context.Context) (string, error) {
					return e.run(ctx, in.Command, time.Duration(in.Timeout)*time.Second)
				},
			}, nil
		},
	}
}

func (e *Env) run(ctx context.Context, command string, timeout time.Duration) (string, error) {
	limited, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	var out capped
	cmd := exec.CommandContext(limited, "bash", "-c", command)
	cmd.Dir = e.Root
	cmd.Env = childEnv(os.Environ())
	cmd.Stdout, cmd.Stderr = &out, &out
	// The command gets its own process group so that its children stop with it.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	killGroup := func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.Cancel = killGroup
	cmd.WaitDelay = 2 * time.Second

	if err := cmd.Start(); err != nil {
		return "", err
	}
	err := cmd.Wait()
	_ = killGroup() // stop anything left in the background

	text := out.String()
	var exit *exec.ExitError
	switch {
	case ctx.Err() != nil:
		return "", fmt.Errorf("interrupted by the user\n%s", text)
	case limited.Err() != nil:
		return "", fmt.Errorf("timed out after %s\n%s", timeout, text)
	case errors.As(err, &exit):
		return "", fmt.Errorf("exit code %d\n%s", exit.ExitCode(), text)
	case err != nil && !errors.Is(err, exec.ErrWaitDelay):
		return "", fmt.Errorf("%w\n%s", err, text)
	}
	if text == "" {
		return "[no output, exit code 0]", nil
	}
	return text, nil
}

// childEnv keeps the harness's own API credentials away from commands.
func childEnv(env []string) []string {
	var kept []string
	for _, kv := range env {
		name, _, _ := strings.Cut(kv, "=")
		if name != "ANTHROPIC_API_KEY" && name != "ANTHROPIC_AUTH_TOKEN" {
			kept = append(kept, kv)
		}
	}
	return kept
}
