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
	"testing"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"

	"jumper/internal/session"
	"jumper/internal/tools"
)

// cutOff is a stop value for a response that breaks off without an ending.
const cutOff = "cut off"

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
	// iterations, if set, is reported as the usage of each attempt.
	iterations []map[string]any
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
		stream(w, replies[len(f.requests)-1], f.iterations)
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
		Out:     &f.out,
		Notify:  func(kind Note, text string) { fmt.Fprintln(&f.status, kind, text) },
		Session: session.New(env.Root, "claude-opus-5-6", "sys", nil),
		Approve: func(_ context.Context, c *tools.Call) Decision {
			f.asked = append(f.asked, c.Summary)
			return decision
		},
	}
	return f
}

func stream(w io.Writer, r reply, iterations []map[string]any) {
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
	if r.stop == cutOff {
		return
	}
	usage := map[string]any{"output_tokens": 5}
	if iterations != nil {
		usage["iterations"] = iterations
	}
	send(map[string]any{"type": "message_delta", "delta": map[string]any{"stop_reason": r.stop}, "usage": usage})
	send(map[string]any{"type": "message_stop"})
}

func (f *fixture) write(t *testing.T, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(f.env.Root, name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
