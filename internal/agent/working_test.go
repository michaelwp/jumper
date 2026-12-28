package agent

import (
	"context"
	"slices"
	"testing"

	"jumper/internal/tools"
)

func TestWorkingFollowsTheTurn(t *testing.T) {
	f := setup(t, Allow,
		reply{"tool_use", []map[string]any{thinking("", "s"), use("t1", "bash", `{"command":"true"}`)}},
		reply{"end_turn", []map[string]any{text("ok")}},
	)
	var got []string
	f.Working = func(l string) {
		if len(got) == 0 || got[len(got)-1] != l {
			got = append(got, l)
		}
	}
	f.Approve = func(context.Context, *tools.Call) Decision {
		if got[len(got)-1] != "" {
			t.Error("still animating during a question")
		}
		return Allow
	}
	if err := f.Turn(context.Background(), "go"); err != nil {
		t.Fatal(err)
	}
	want := []string{"Thinking", "Preparing the next step", "", "Running", "Thinking", ""}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestWorkingStopsOnError(t *testing.T) {
	f := setup(t, Allow, reply{"refusal", nil})
	last := "unset"
	f.Working = func(l string) { last = l }
	if err := f.Turn(context.Background(), "go"); err == nil || last != "" {
		t.Errorf("error %v, still showing %q", err, last)
	}
}
