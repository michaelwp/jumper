package tools

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestBash(t *testing.T) {
	t.Setenv("ANTHROPIC_API_KEY", "secret")
	e, call := setup(t)
	if out, err := call("bash", m{"command": "pwd; echo err >&2; echo \"key=$ANTHROPIC_API_KEY\""}); err != nil || out != e.Root+"\nerr\nkey=\n" {
		t.Fatalf("%q %v", out, err)
	}
	_, err := call("bash", m{"command": "echo no; exit 3"})
	wantErr(t, err, "exit code 3\nno")
	out, err := call("bash", m{"command": "head -c 1000000 /dev/zero | tr '\\0' x; echo END"})
	if err != nil || len(out) > maxOutput+100 || !strings.HasSuffix(out, "END\n") {
		t.Fatal(len(out), err)
	}
}

func TestBashStopsWholeGroup(t *testing.T) {
	t.Parallel()
	e, call := setup(t)
	start := time.Now()
	_, err := call("bash", m{"command": "(sleep 3; touch late) & sleep 30", "timeout_seconds": 1})
	wantErr(t, err, "timed out")
	if _, err := call("bash", m{"command": "(sleep 3; touch late) >/dev/null 2>&1 &"}); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Fatalf("took %s", d)
	}
	time.Sleep(3500 * time.Millisecond)
	if _, err := os.Stat(filepath.Join(e.Root, "late")); err == nil {
		t.Fatal("a background child outlived the command")
	}
}

func TestBashDoesNotWaitForBackgroundOutput(t *testing.T) {
	t.Parallel()
	_, call := setup(t)
	start := time.Now()
	out, err := call("bash", m{"command": "sleep 30 & echo started"}) // sleep keeps the output open
	if err != nil || out != "started\n" || time.Since(start) > 10*time.Second {
		t.Errorf("%q %v after %s", out, err, time.Since(start))
	}
}

func TestBashChecksInput(t *testing.T) {
	_, call := setup(t)
	_, err := call("bash", m{"command": " \n"})
	wantErr(t, err, "empty")
	_, err = call("bash", m{"command": "true", "timeout_seconds": 601})
	wantErr(t, err, "between 1 and 600")
}
