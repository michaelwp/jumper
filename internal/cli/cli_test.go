package cli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"jumper/internal/agent"
	"jumper/internal/settings"
	"jumper/internal/tools"
)

func TestParseOptions(t *testing.T) {
	o, err := parseOptions(nil, settings.Settings{})
	if err != nil || o.Effort != "medium" || o.MaxSteps != 100 || o.MaxTokens != 128000 || o.Confirm != "ask" {
		t.Fatalf("defaults %+v %v", o, err)
	}
	for _, args := range [][]string{{"hello"}, {"-effort", "huge"}, {"-continue", "-resume", "x"}, {"-nope"}, {"-confirm", "x"}, {"-max-steps", "0"}} {
		if _, err := parseOptions(args, settings.Settings{}); err == nil {
			t.Errorf("accepted %v", args)
		}
	}
}

func TestIsCommand(t *testing.T) {
	for line, want := range map[string]bool{"/help": true, "/typo": true, "/set confirm ask": true, "/allowed remove 1": true, "/new idea": false, "/etc/hosts is wrong": false, "/tmp/x": false, "hi": false} {
		if isCommand(line) != want {
			t.Errorf("isCommand(%q) = %v", line, !want)
		}
	}
}

func TestSystemPromptPrefersAgentsFile(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "CLAUDE.md"), []byte("from claude"), 0o644); err != nil {
		t.Fatal(err)
	}
	if s, err := systemPrompt(dir); err != nil || !strings.Contains(s, "from claude") {
		t.Fatal(s, err)
	}
	if err := os.WriteFile(filepath.Join(dir, "AGENTS.md"), []byte("from agents"), 0o644); err != nil {
		t.Fatal(err)
	}
	if s, err := systemPrompt(dir); err != nil || !strings.Contains(s, "from agents") || strings.Contains(s, "from claude") {
		t.Fatal(s, err)
	}
}

func TestSystemPromptStaysInside(t *testing.T) {
	dir, outside := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "key"), []byte("private"), 0o600); err != nil {
		t.Fatal(err)
	}
	agents := filepath.Join(dir, "AGENTS.md")
	if err := os.Symlink(filepath.Join(outside, "key"), agents); err != nil {
		t.Fatal(err)
	}
	if s, err := systemPrompt(dir); err == nil || !strings.Contains(err.Error(), "AGENTS.md is a link") || s != "" {
		t.Errorf("%q %v", s, err)
	}

	// A link to another file in the project is fine.
	if err := os.Remove(agents); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "CLAUDE.md"), []byte("shared"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("CLAUDE.md", agents); err != nil {
		t.Fatal(err)
	}
	if s, err := systemPrompt(dir); err != nil || !strings.Contains(s, "from AGENTS.md:\n\nshared") {
		t.Errorf("%q %v", s, err)
	}
}

func TestPromptJoinsPastedLines(t *testing.T) {
	u := &plain{lines: readLines(strings.NewReader("one\r\ntwo\n")), out: &bytes.Buffer{}}
	if s, ok := u.prompt(); !ok || s != "one\ntwo" {
		t.Fatalf("%q %v", s, ok)
	}
	if _, ok := u.prompt(); ok {
		t.Fatal("no end of input")
	}
}

func TestApprove(t *testing.T) {
	ask := func(call *tools.Call, early string, answers ...string) (agent.Decision, string) {
		lines, out := make(chan string, 10), &bytes.Buffer{}
		if early != "" {
			lines <- early
		}
		go func() {
			time.Sleep(50 * time.Millisecond) // after the question
			for _, a := range answers {
				lines <- a
			}
			close(lines)
		}()
		return (&plain{lines: lines, out: out}).approve(context.Background(), call), out.String()
	}
	always := &tools.Call{AlwaysKey: "this"}
	for _, c := range []struct {
		call    *tools.Call
		early   string
		answers []string
		want    agent.Decision
	}{
		{always, "", []string{"y"}, agent.Allow},
		{always, "", []string{"huh", " A "}, agent.AllowAlways},
		{&tools.Call{}, "", []string{"a", "n"}, agent.Deny}, // "always" is not on offer
		{always, "y", nil, agent.Deny},                      // typed before the question
		{always, "", nil, agent.Deny},
	} {
		if got, _ := ask(c.call, c.early, c.answers...); got != c.want {
			t.Errorf("early %q, answers %q: got %v, want %v", c.early, c.answers, got, c.want)
		}
	}
	if _, out := ask(&tools.Call{Detail: "rm\x1b[2K"}, "", "n"); strings.Contains(out, "\x1b") {
		t.Errorf("escape reached the terminal: %q", out)
	}
	if (&plain{out: &bytes.Buffer{}}).approve(context.Background(), always) != agent.Deny {
		t.Error("allowed with nobody to ask")
	}
}

func TestQuestionEndsWhenInterrupted(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	u := &plain{lines: make(chan string), out: &bytes.Buffer{}}
	if u.approve(ctx, &tools.Call{}) != agent.Deny {
		t.Error("allowed after an interrupt")
	}
}
