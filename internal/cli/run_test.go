package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2"

	"jumper/internal/agent"
	"jumper/internal/tools"
)

// isolate gives the test its own home and working directory and an API that
// answers "pong" to everything. It returns the request bodies.
func isolate(t *testing.T) *[]string {
	t.Helper()
	var bodies []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		bodies = append(bodies, string(b))
		w.Header().Set("Content-Type", "text/event-stream")
		for _, e := range []string{
			`{"type":"message_start","message":{"id":"m","type":"message","role":"assistant","model":"x","content":[],"usage":{"input_tokens":3,"output_tokens":0}}}`,
			`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
			`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"pong"}}`,
			`{"type":"content_block_stop","index":0}`,
			`{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":2}}`,
			`{"type":"message_stop"}`,
		} {
			typ, _, _ := strings.Cut(strings.TrimPrefix(e, `{"type":"`), `"`)
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", typ, e)
		}
	}))
	t.Cleanup(srv.Close)
	t.Setenv("HOME", t.TempDir())
	t.Setenv("ANTHROPIC_API_KEY", "test")
	t.Setenv("ANTHROPIC_BASE_URL", srv.URL)
	t.Chdir(t.TempDir())
	return &bodies
}

// run calls Run with the given standard input and returns standard output.
func run(t *testing.T, stdin string, args ...string) (string, error) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "in"), []byte(stdin), 0o600); err != nil {
		t.Fatal(err)
	}
	in, err := os.Open(filepath.Join(dir, "in"))
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	out, err := os.Create(filepath.Join(dir, "out"))
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	oldIn, oldOut := os.Stdin, os.Stdout
	os.Stdin, os.Stdout = in, out
	defer func() { os.Stdin, os.Stdout = oldIn, oldOut }()
	runErr := Run(args)
	b, err := os.ReadFile(out.Name())
	if err != nil {
		t.Fatal(err)
	}
	return string(b), runErr
}

func TestRunAndResume(t *testing.T) {
	bodies := isolate(t)
	if out, err := run(t, "", "-p", "first"); err != nil || out != "pong\n" {
		t.Fatalf("%q %v", out, err)
	}
	if _, err := run(t, "second\n", "-continue", "-model", "other-model"); err != nil {
		t.Fatal(err)
	}
	last := (*bodies)[1]
	for _, want := range []string{"first", "pong", "second", `"model":"other-model"`} {
		if !strings.Contains(last, want) {
			t.Errorf("the resumed request lacks %q", want)
		}
	}

	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	saved, err := filepath.Glob(filepath.Join(home, ".jumper", "sessions", "*.json"))
	if err != nil || len(saved) != 1 {
		t.Fatalf("saved %v %v", saved, err)
	}
	id := strings.TrimSuffix(filepath.Base(saved[0]), ".json")
	t.Chdir(t.TempDir()) // -resume works from anywhere; -continue does not
	if _, err := run(t, "third", "-resume", id); err != nil || !strings.Contains((*bodies)[2], "second") {
		t.Errorf("resume by id: %v", err)
	}
	if _, err := run(t, "x", "-continue"); err == nil {
		t.Error("continued a session from another directory")
	}
}

func TestRunErrors(t *testing.T) {
	bodies := isolate(t)
	for name, args := range map[string][]string{"empty prompt": nil, "bad flag": {"-nope"}, "bad id": {"-p", "x", "-resume", "../x"}} {
		if _, err := run(t, " \n", args...); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	if len(*bodies) != 0 {
		t.Error("sent a request")
	}
}

func TestResumeAfterToolsChanged(t *testing.T) {
	isolate(t)
	opts, err := parseOptions(nil)
	if err != nil {
		t.Fatal(err)
	}
	a, err := newApp(opts, newConsole(true, false))
	if err != nil {
		t.Fatal(err)
	}
	s := a.agent.Session
	s.Tools = []byte(`[]`)
	s.Messages = append(s.Messages, []byte(`{"role":"assistant","content":[{"type":"thinking","thinking":"","signature":"s"},{"type":"text","text":"a"}]}`))
	if err := a.agent.Save(s); err != nil {
		t.Fatal(err)
	}
	opts.cont = true
	if a, err = newApp(opts, newConsole(true, false)); err != nil {
		t.Fatal(err)
	}
	if got := string(a.agent.Session.Messages[0]); strings.Contains(got, "thinking") || !strings.Contains(got, `"a"`) {
		t.Errorf("history %s", got)
	}
}

func TestRepl(t *testing.T) {
	isolate(t)
	opts, err := parseOptions(nil)
	if err != nil {
		t.Fatal(err)
	}
	a, err := newApp(opts, newConsole(true, false))
	if err != nil {
		t.Fatal(err)
	}
	var out, answer bytes.Buffer
	lines := make(chan string)
	a.ui, a.agent.Out = &plain{lines: lines, out: &out}, &answer
	first := a.agent.Session.ID

	done := make(chan error)
	go func() { done <- a.repl() }()
	// Lines that arrive within 30 ms of each other are joined as a paste.
	for _, l := range []string{"", "/help", "/nope", "ping", "/usage", "/new", "/welcome", "/exit"} {
		lines <- l
		time.Sleep(60 * time.Millisecond)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if answer.String() != "pong\n" {
		t.Errorf("answer %q", answer.String())
	}
	for _, want := range []string{"Welcome!", "/usage ", "unknown command /nope", "input 3 · cache read 0 · cache write 0 · output 2", "new session"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("the output lacks %q", want)
		}
	}
	if strings.Count(out.String(), "Welcome!") != 2 {
		t.Error("expected the welcome at the start and for /welcome")
	}
	if a.agent.Session.ID == first {
		t.Error("/new kept the session")
	}
}

func TestExplain(t *testing.T) {
	for status, want := range map[int]string{401: "ant auth login", 429: "rate limited"} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) }))
		isolate(t)
		t.Setenv("ANTHROPIC_BASE_URL", srv.URL)
		_, err := run(t, "", "-p", "x")
		srv.Close()
		var api *anthropic.Error
		if err == nil || !strings.Contains(err.Error(), want) || !errors.As(err, &api) {
			t.Errorf("%d: %v", status, err)
		}
	}
	if explain(nil) != nil {
		t.Error("made up an error")
	}
}

func TestYesSkipsQuestions(t *testing.T) {
	isolate(t)
	for _, yes := range []bool{false, true} {
		a, err := newApp(options{yes: yes}, newConsole(true, false))
		if err != nil {
			t.Fatal(err)
		}
		want := agent.Deny // there is nobody to ask
		if yes {
			want = agent.Allow
		}
		if got := a.agent.Approve(context.Background(), &tools.Call{Ask: true}); got != want || a.asks == yes {
			t.Errorf("-yes=%v: decision %v, asks %v", yes, got, a.asks)
		}
	}
}

func TestHasProfile(t *testing.T) {
	isolate(t)
	if hasProfile() {
		t.Error("found a sign-in in an empty home")
	}
	dir := filepath.Join(os.Getenv("HOME"), ".config", "anthropic", "credentials")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if hasProfile() {
		t.Error("an empty folder is not a sign-in")
	}
	if err := os.WriteFile(filepath.Join(dir, "default.json"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if !hasProfile() {
		t.Error("missed the sign-in")
	}
}
