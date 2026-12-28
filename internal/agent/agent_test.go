package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"

	"jumper/internal/session"
	"jumper/internal/tools"
)

// reply is one scripted API response.
type reply struct {
	stop   string
	blocks []map[string]any
}

func text(s string) map[string]any { return map[string]any{"type": "text", "text": s} }
func thinking(s, sig string) map[string]any {
	return map[string]any{"type": "thinking", "thinking": s, "signature": sig}
}
func use(id, name, input string) map[string]any {
	return map[string]any{"type": "tool_use", "id": id, "name": name, "input": input}
}

type request struct {
	Model    string            `json:"model"`
	System   json.RawMessage   `json:"system"`
	Tools    json.RawMessage   `json:"tools"`
	Messages []json.RawMessage `json:"messages"`
}

type fixture struct {
	*Agent
	env      *tools.Env
	out      bytes.Buffer
	status   bytes.Buffer
	requests []request
	bodies   []string
	asked    []string
}

func setup(t *testing.T, decision Decision, replies ...reply) *fixture {
	t.Helper()
	f := &fixture{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var req request
		if err := json.Unmarshal(body, &req); err != nil {
			t.Error(err)
		}
		f.requests = append(f.requests, req)
		f.bodies = append(f.bodies, string(body))
		if len(f.requests) > len(replies) {
			t.Errorf("unexpected request %d", len(f.requests))
			w.WriteHeader(400)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		stream(w, replies[len(f.requests)-1])
	}))
	t.Cleanup(srv.Close)
	env, err := tools.NewEnv(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f.env = env
	f.Agent = &Agent{
		Client:    anthropic.NewClient(option.WithBaseURL(srv.URL), option.WithAPIKey("test"), option.WithMaxRetries(0)),
		Tools:     env.All(),
		Effort:    "medium",
		MaxTokens: 1000, MaxSteps: 5,
		Out: &f.out, Status: &f.status,
		Session: session.New(env.Root, "claude-opus-5-6", "sys", nil),
		Approve: func(_ context.Context, c *tools.Call) Decision {
			f.asked = append(f.asked, c.Summary)
			return decision
		},
	}
	return f
}

func stream(w io.Writer, r reply) {
	send := func(v map[string]any) {
		b, _ := json.Marshal(v)
		fmt.Fprintf(w, "event: %s\ndata: %s\n\n", v["type"], b)
	}
	send(map[string]any{"type": "message_start", "message": map[string]any{
		"id": "msg", "type": "message", "role": "assistant", "model": "claude-opus-5-6", "content": []any{},
		"stop_reason": nil, "usage": map[string]any{"input_tokens": 10, "output_tokens": 0}}})
	for i, b := range r.blocks {
		start, deltas := map[string]any{}, []map[string]any{}
		for k, v := range b {
			start[k] = v
		}
		switch b["type"] {
		case "text":
			start["text"] = ""
			deltas = append(deltas, map[string]any{"type": "text_delta", "text": b["text"]})
		case "thinking":
			start["thinking"], start["signature"] = "", ""
			deltas = append(deltas, map[string]any{"type": "thinking_delta", "thinking": b["thinking"]},
				map[string]any{"type": "signature_delta", "signature": b["signature"]})
		case "tool_use":
			start["input"] = map[string]any{}
			in := b["input"].(string)
			deltas = append(deltas, map[string]any{"type": "input_json_delta", "partial_json": in[:len(in)/2]},
				map[string]any{"type": "input_json_delta", "partial_json": in[len(in)/2:]})
		}
		send(map[string]any{"type": "content_block_start", "index": i, "content_block": start})
		for _, d := range deltas {
			send(map[string]any{"type": "content_block_delta", "index": i, "delta": d})
		}
		send(map[string]any{"type": "content_block_stop", "index": i})
	}
	send(map[string]any{"type": "message_delta", "delta": map[string]any{"stop_reason": r.stop}, "usage": map[string]any{"output_tokens": 5}})
	send(map[string]any{"type": "message_stop"})
}

func (f *fixture) write(t *testing.T, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(f.env.Root, name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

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
	if err := f.Turn(context.Background(), "go"); err != nil {
		t.Fatal(err)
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

func TestStepLimit(t *testing.T) {
	r := reply{"tool_use", []map[string]any{use("t", "glob", `{"pattern":"*"}`)}}
	f := setup(t, Allow, r, r)
	f.MaxSteps = 2
	if err := f.Turn(context.Background(), "go"); err == nil || !strings.Contains(err.Error(), "2 steps") {
		t.Fatal(err)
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

func TestCleanHidesEscapes(t *testing.T) {
	if got := Clean("a\x1b[2K\rb\u202e\n"); strings.ContainsAny(got, "\x1b\r\u202e") || !strings.HasSuffix(got, "\n") {
		t.Fatalf("%q", got)
	}
}
