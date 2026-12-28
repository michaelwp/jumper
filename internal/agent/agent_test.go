package agent

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// reply is one scripted API response.

func TestToolLoop(t *testing.T) {
	f := setup(t, Allow,
		reply{"tool_use", []map[string]any{thinking("Reading both", "sig1"), use("t1", "read_file", `{"path":"a"}`), use("t2", "read_file", `{"path":"b"}`)}},
		reply{"tool_use", []map[string]any{use("t3", "edit_file", `{"path":"a","old_text":"<A>","new_text":"Z"}`)}},
		reply{"end_turn", []map[string]any{text("Done.")}},
	)
	f.write(t, "a", "<A>")
	f.write(t, "b", "B")
	if err := f.Turn(context.Background(), "go"); err != nil {
		t.Fatal(err)
	}
	if f.out.String() != "Done.\n" {
		t.Errorf("output %q", f.out.String())
	}
	if b, _ := os.ReadFile(filepath.Join(f.env.Root, "a")); string(b) != "Z" {
		t.Errorf("file %q", b)
	}
	if len(f.asked) != 1 || f.asked[0] != "edit a" {
		t.Errorf("asked %v", f.asked)
	}
	// Both results come back in order in a single message.
	res := string(f.requests[1].Messages[2])
	if i, j := strings.Index(res, `"t1"`), strings.Index(res, `"t2"`); i < 0 || j < i {
		t.Errorf("results %s", res)
	}
	if as := string(f.requests[1].Messages[1]); !strings.Contains(as, `"signature":"sig1"`) || !strings.Contains(as, `"input":{"path":"a"}`) {
		t.Errorf("assistant turn %s", as)
	}
	// History only grows; the prefix must not change by a byte.
	for i := 1; i < len(f.requests); i++ {
		prev, cur := f.requests[i-1], f.requests[i]
		if !bytes.Equal(prev.System, cur.System) || !bytes.Equal(prev.Tools, cur.Tools) {
			t.Error("system or tools changed")
		}
		for j := range prev.Messages {
			if !bytes.Equal(prev.Messages[j], cur.Messages[j]) {
				t.Errorf("message %d changed:\n%s\n%s", j, prev.Messages[j], cur.Messages[j])
			}
		}
	}
	for _, want := range []string{`"fallbacks":"default"`, `"compact_20260112"`, `"effort":"medium"`, `"display":"updates"`, `"eager_input_streaming":true`} {
		if !strings.Contains(f.bodies[0], want) {
			t.Errorf("the request lacks %s", want)
		}
	}
	if f.Usage.Input != 30 || f.Usage.Output != 15 {
		t.Errorf("usage %+v", f.Usage)
	}
}

func TestRefusalRemovesExchange(t *testing.T) {
	f := setup(t, Allow,
		reply{"end_turn", []map[string]any{text("hi")}},
		reply{"refusal", []map[string]any{use("t1", "bash", `{"command":"touch x"}`)}},
	)
	if err := f.Turn(context.Background(), "one"); err != nil {
		t.Fatal(err)
	}
	if err := f.Turn(context.Background(), "two"); err == nil || !strings.Contains(err.Error(), "declined") {
		t.Fatal(err)
	}
	if len(f.Session.Messages) != 2 || len(f.asked) != 0 {
		t.Errorf("%d messages, asked %v", len(f.Session.Messages), f.asked)
	}
}

func TestStepLimit(t *testing.T) {
	r := reply{"tool_use", []map[string]any{use("t", "glob", `{"pattern":"*"}`)}}
	f := setup(t, Allow, r, r)
	f.MaxSteps = 2
	if err := f.Turn(context.Background(), "go"); err == nil || !strings.Contains(err.Error(), "2 steps") {
		t.Fatal(err)
	}
}
