package agent

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"jumper/internal/session"
)

func TestStopReasons(t *testing.T) {
	for _, c := range []struct {
		stop     string
		wantErr  string
		messages int // kept in the history afterwards
	}{
		{"end_turn", "", 2},
		{"max_tokens", "output limit", 2},
		{"model_context_window_exceeded", "/new", 2},
		{"schema_enforcement_failed", "valid output", 1}, // the answer is not usable
		{"refusal", "declined", 0},
		{cutOff, "ended early", 1},
	} {
		f := setup(t, Allow, reply{c.stop, []map[string]any{text("partial")}})
		err := f.Turn(context.Background(), "go")
		if (err == nil) != (c.wantErr == "") || err != nil && !strings.Contains(err.Error(), c.wantErr) {
			t.Errorf("%s: error %v, want %q", c.stop, err, c.wantErr)
		}
		if n := len(f.Session.Messages); n != c.messages {
			t.Errorf("%s: %d messages kept, want %d", c.stop, n, c.messages)
		}
		if !strings.HasSuffix(f.out.String(), "partial\n") {
			t.Errorf("%s: output %q does not end its line", c.stop, f.out.String())
		}
	}
}

func TestPausedTurnGoesOn(t *testing.T) {
	f := setup(t, Allow,
		reply{"pause_turn", []map[string]any{text("one")}},
		reply{"end_turn", []map[string]any{text("two")}},
	)
	if err := f.Turn(context.Background(), "go"); err != nil || f.out.String() != "one\ntwo\n" {
		t.Errorf("%q %v", f.out.String(), err)
	}
}

func TestCanGoOnAfterAnError(t *testing.T) {
	f := setup(t, Allow, reply{cutOff, nil}, reply{"end_turn", []map[string]any{text("ok")}})
	if err := f.Turn(context.Background(), "first"); err == nil {
		t.Fatal("no error")
	}
	if err := f.Turn(context.Background(), "second"); err != nil {
		t.Fatal(err)
	}
	if got := f.requests[1].Messages; len(got) != 2 || !strings.Contains(string(got[0]), "first") {
		t.Errorf("sent %s", got)
	}
}

func TestSaving(t *testing.T) {
	f := setup(t, Allow, reply{"end_turn", []map[string]any{text("ok")}})
	var saved []int
	f.Save = func(s *session.Session) error { saved = append(saved, len(s.Messages)); return nil }
	if err := f.Turn(context.Background(), "go"); err != nil || len(saved) != 2 || saved[1] != 2 {
		t.Errorf("saved %v, %v", saved, err)
	}

	f = setup(t, Allow) // no request is expected
	full := errors.New("disk full")
	f.Save = func(*session.Session) error { return full }
	if err := f.Turn(context.Background(), "go"); !errors.Is(err, full) {
		t.Errorf("error %v", err)
	}
}

func TestUsageCountsEveryAttempt(t *testing.T) {
	f := setup(t, Allow, reply{"end_turn", []map[string]any{text("ok")}})
	f.iterations = []map[string]any{
		{"type": "compaction", "input_tokens": 100, "output_tokens": 20},
		{"type": "message", "input_tokens": 1, "cache_read_input_tokens": 2, "cache_creation_input_tokens": 3, "output_tokens": 4},
	}
	if err := f.Turn(context.Background(), "go"); err != nil {
		t.Fatal(err)
	}
	if want := (Usage{Input: 101, CacheRead: 2, CacheWrite: 3, Output: 24}); f.Usage != want {
		t.Errorf("got %+v, want %+v", f.Usage, want)
	}
}

// A saved session is compared with this, so it must not vary between runs.
func TestToolsJSONIsStable(t *testing.T) {
	f := setup(t, Allow)
	first, err := ToolsJSON(f.Tools)
	if err != nil {
		t.Fatal(err)
	}
	for range 20 {
		if again, err := ToolsJSON(f.Tools); err != nil || !bytes.Equal(first, again) {
			t.Fatalf("changed: %v", err)
		}
	}
}
