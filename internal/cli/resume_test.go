package cli

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"jumper/internal/settings"
)

func TestOfferPrevious(t *testing.T) {
	bodies := isolate(t)
	// start runs a whole interactive session with these answers.
	start := func(args []string, say ...string) string {
		t.Helper()
		opts, err := parseOptions(args, settings.Settings{})
		if err != nil {
			t.Fatal(err)
		}
		lines := make(chan string)
		var out bytes.Buffer
		a, err := newApp(testHome(t), opts, &plain{lines: lines, out: &out, answer: &out})
		if err != nil {
			t.Fatal(err)
		}
		go func() {
			defer close(lines)
			for _, s := range say {
				time.Sleep(100 * time.Millisecond) // after the question
				lines <- s
			}
		}()
		if err := a.repl(); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
	const asks = "Continue the last session?"
	messages := func() int {
		t.Helper()
		var body struct {
			Messages []json.RawMessage `json:"messages"`
		}
		if err := json.Unmarshal([]byte((*bodies)[len(*bodies)-1]), &body); err != nil {
			t.Fatal(err)
		}
		return len(body.Messages)
	}

	if out := start(nil, "first task"); strings.Contains(out, asks) || messages() != 1 {
		t.Errorf("asked without an earlier session, or %d messages:\n%s", messages(), out)
	}
	out := start(nil, "c", "second task")
	if !strings.Contains(out, asks) || !strings.Contains(out, "just now: first task") || !strings.Contains(out, "> first task\n\npong\n") {
		t.Errorf("%s", out)
	}
	if n := messages(); n != 3 {
		t.Errorf("%d messages after continuing", n)
	}
	if out := start(nil, "n", "third task"); !strings.Contains(out, "second task") || messages() != 1 {
		t.Errorf("%d messages in a new session:\n%s", messages(), out)
	}
	if out := start([]string{"-continue"}, "more"); strings.Contains(out, asks) || !strings.Contains(out, "> third task") || messages() != 3 {
		t.Errorf("-continue: %d messages:\n%s", messages(), out)
	}
	before := len(*bodies)
	if start(nil); len(*bodies) != before { // quits at the question
		t.Error("sent something")
	}
	t.Chdir(t.TempDir())
	if out := start(nil); strings.Contains(out, asks) {
		t.Errorf("offered the session of another directory:\n%s", out)
	}
}

func TestAgo(t *testing.T) {
	for d, want := range map[time.Duration]string{
		time.Second: "just now", time.Minute: "1 minute ago", 90 * time.Minute: "1 hour ago",
		5 * time.Hour: "5 hours ago", 49 * time.Hour: "2 days ago",
	} {
		if got := ago(d); got != want {
			t.Errorf("%v: %s", d, got)
		}
	}
}
