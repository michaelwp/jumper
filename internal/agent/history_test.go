package agent

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestFallbackDropsEarlierModelsBlocks(t *testing.T) {
	fb := map[string]any{"type": "fallback", "from": map[string]any{"model": "a"}, "to": map[string]any{"model": "b"}}
	f := setup(t, Allow,
		reply{"tool_use", []map[string]any{thinking("", "s1"), text("partial"), use("t1", "bash", `{"command":"touch x"}`), fb, use("t2", "bash", `{"command":"true"}`)}},
		reply{"end_turn", []map[string]any{text("ok")}},
	)
	if err := f.Turn(context.Background(), "go"); err != nil {
		t.Fatal(err)
	}
	as, res := string(f.requests[1].Messages[1]), string(f.requests[1].Messages[2])
	if strings.Contains(as, "s1") || strings.Contains(as, `"t1"`) || strings.Contains(res, `"t1"`) {
		t.Errorf("stale blocks were sent: %s %s", as, res)
	}
	if !strings.Contains(as, "partial") || !strings.Contains(as, `"fallback"`) || !strings.Contains(as, `"t2"`) {
		t.Errorf("blocks are missing: %s", as)
	}
}

func TestStripThinking(t *testing.T) {
	got, err := StripThinking([]json.RawMessage{
		json.RawMessage(`{"role":"assistant","content":[{"type":"thinking","thinking":"","signature":"s"},{"type":"text","text":"a"}]}`),
		json.RawMessage(`{"role":"assistant","content":[{"type":"thinking","thinking":"","signature":"s"}]}`),
	})
	if err != nil || len(got) != 1 || string(got[0]) != `{"role":"assistant","content":[{"type":"text","text":"a"}]}` {
		t.Fatalf("%s %v", got, err)
	}
}

func TestLastExchange(t *testing.T) {
	var msgs []json.RawMessage
	for _, m := range []string{
		`{"role":"user","content":[{"type":"text","text":"old"}]}`,
		`{"role":"assistant","content":[{"type":"text","text":"old answer"}]}`,
		`{"role":"user","content":[{"type":"text","text":"new"}]}`,
		`{"role":"assistant","content":[{"type":"thinking","thinking":"x"},{"type":"text","text":"looking"},{"type":"tool_use","id":"t"}]}`,
		`{"role":"user","content":[{"type":"tool_result","tool_use_id":"t","content":[{"type":"text","text":"secret"}]}]}`,
		`{"role":"assistant","content":[{"type":"text","text":"done"}]}`,
	} {
		msgs = append(msgs, json.RawMessage(m))
	}
	if m, a := LastExchange(msgs); m != "new" || a != "looking\n\ndone" {
		t.Errorf("%q %q", m, a)
	}
	if m, a := LastExchange(msgs[:3]); m != "new" || a != "" {
		t.Errorf("%q %q", m, a)
	}
}
