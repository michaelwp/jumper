package agent

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"jumper/internal/tools"
)

func TestReadThenEditInOneResponse(t *testing.T) {
	f := setup(t, Allow,
		reply{"tool_use", []map[string]any{use("t1", "read_file", `{"path":"a"}`), use("t2", "edit_file", `{"path":"a","old_text":"A","new_text":"Z"}`)}},
		reply{"end_turn", []map[string]any{text("ok")}},
	)
	f.write(t, "a", "A")
	if err := f.Turn(context.Background(), "go"); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(f.env.Root, "a")); string(b) != "Z" {
		t.Errorf("file %q, status %s", b, f.status.String())
	}
}

func TestDenied(t *testing.T) {
	f := setup(t, Deny,
		reply{"tool_use", []map[string]any{use("t1", "bash", `{"command":"touch x"}`)}},
		reply{"end_turn", []map[string]any{text("ok")}},
	)
	if err := f.Turn(context.Background(), "go"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(f.env.Root, "x")); err == nil {
		t.Error("a denied command ran")
	}
	if !strings.Contains(string(f.requests[1].Messages[2]), "did not allow") {
		t.Error("the model was not told")
	}
}

func TestAlwaysCoversOnlyTheSameCommand(t *testing.T) {
	f := setup(t, AllowAlways,
		reply{"tool_use", []map[string]any{use("t1", "bash", `{"command":"true"}`), use("t2", "bash", `{"command":"true"}`), use("t3", "bash", `{"command":"true; true"}`)}},
		reply{"end_turn", []map[string]any{text("ok")}},
	)
	previews := 0
	f.Preview = func(*tools.Call) { previews++ }
	if err := f.Turn(context.Background(), "go"); err != nil {
		t.Fatal(err)
	}
	if previews != 1 {
		t.Errorf("%d previews of calls that ran without a question", previews)
	}
	if len(f.asked) != 2 {
		t.Errorf("asked %v", f.asked)
	}
}

func TestBadCallsAreNotRun(t *testing.T) {
	f := setup(t, Allow,
		reply{"tool_use", []map[string]any{use("t1", "bash", `{"command":"touch x`), use("t2", "nope", `{}`)}},
		reply{"max_tokens", []map[string]any{use("t3", "bash", `{"command":"touch y"}`)}},
		reply{"end_turn", []map[string]any{text("ok")}},
	)
	if err := f.Turn(context.Background(), "go"); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"x", "y"} {
		if _, err := os.Stat(filepath.Join(f.env.Root, n)); err == nil {
			t.Errorf("%s was created", n)
		}
	}
	if s := string(f.requests[2].Messages[4]); !strings.Contains(s, "stopped early") || !strings.Contains(s, `"is_error":true`) {
		t.Errorf("result %s", s)
	}
}

func TestInterruptKeepsHistoryValid(t *testing.T) {
	f := setup(t, Allow, reply{"tool_use", []map[string]any{use("t1", "bash", `{"command":"sleep 20"}`), use("t2", "bash", `{"command":"touch x"}`)}})
	ctx, cancel := context.WithCancel(context.Background())
	f.Approve = func(context.Context, *tools.Call) Decision { cancel(); return Allow }
	if err := f.Turn(ctx, "go"); err == nil {
		t.Fatal("no error")
	}
	last := string(f.Session.Messages[len(f.Session.Messages)-1])
	if !strings.Contains(last, `"t1"`) || !strings.Contains(last, `"t2"`) {
		t.Errorf("a call has no result: %s", last)
	}
}

func TestSetAlways(t *testing.T) {
	a := &Agent{Approve: func(context.Context, *tools.Call) Decision { return Deny }, Working: func(string) {}}
	call := &tools.Call{Ask: true, AlwaysKey: "x"}
	a.SetAlways([]string{"x"})
	if !a.allowed(context.Background(), call) {
		t.Error("a saved answer was asked again")
	}
	if a.allowed(context.Background(), &tools.Call{Ask: true}) {
		t.Error("a call without a key was allowed")
	}
	a.SetAlways(nil)
	if a.allowed(context.Background(), call) {
		t.Error("a removed answer still counts")
	}
}
