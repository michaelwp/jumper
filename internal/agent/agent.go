// Package agent runs the loop between the model and the tools.
package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/packages/param"

	"jumper/internal/session"
	"jumper/internal/tools"
)

type Decision int

const (
	Deny Decision = iota
	Allow
	AllowAlways
)

// Approver asks the user about one tool call. It returns Deny when ctx ends.
type Approver func(ctx context.Context, call *tools.Call) Decision

type Usage struct{ Input, CacheRead, CacheWrite, Output int64 }

type Agent struct {
	Client    anthropic.Client
	Session   *session.Session
	Tools     []tools.Tool
	Effort    string
	MaxTokens int64
	MaxSteps  int       // model requests allowed for one user message
	Out       io.Writer // the model's answer
	Status    io.Writer // tool activity and notices
	Approve   Approver
	Save      func(*session.Session) error
	Usage     Usage

	always map[string]bool
}

// ToolsJSON renders the tool definitions as the session stores them.
func ToolsJSON(ts []tools.Tool) (json.RawMessage, error) { return json.Marshal(toolParams(ts)) }

func toolParams(ts []tools.Tool) []anthropic.BetaToolUnionParam {
	out := make([]anthropic.BetaToolUnionParam, len(ts))
	for i, t := range ts {
		out[i].OfTool = &anthropic.BetaToolParam{
			Name:        t.Name,
			Description: anthropic.String(t.Description),
			InputSchema: anthropic.BetaToolInputSchemaParam{
				Properties:  t.Properties,
				Required:    t.Required,
				ExtraFields: map[string]any{"additionalProperties": false},
			},
			// Long inputs arrive as they are written. The API does not validate
			// them in this mode, so each tool's Plan does.
			EagerInputStreaming: anthropic.Bool(true),
		}
	}
	return out
}

// Turn sends one user message and runs tools until the model is done.
func (a *Agent) Turn(ctx context.Context, prompt string) error {
	start := len(a.Session.Messages)
	if err := a.append(anthropic.NewBetaUserMessage(anthropic.NewBetaTextBlock(prompt))); err != nil {
		return err
	}
	for step := 0; step < a.MaxSteps; step++ {
		msg, err := a.request(ctx)
		if err != nil {
			return err
		}
		a.count(msg)

		switch msg.StopReason {
		case anthropic.BetaStopReasonRefusal:
			// A refused exchange tends to be refused again when it is resent.
			a.Session.Messages = a.Session.Messages[:start]
			if err := a.save(); err != nil {
				return err
			}
			reason := msg.StopDetails.Explanation
			if reason == "" {
				reason = "no explanation given"
			}
			return fmt.Errorf("the model declined this request (%s); the exchange was removed from the conversation, but file changes already made remain", Clean(reason))
		case anthropic.BetaStopReasonSchemaEnforcementFailed:
			return errors.New("the API could not produce valid output; try again")
		}

		blocks := replayable(msg.Content)
		var calls []anthropic.BetaToolUseBlock
		params := make([]anthropic.BetaContentBlockParamUnion, 0, len(blocks))
		for _, b := range blocks {
			params = append(params, b.ToParam())
			if use, ok := b.AsAny().(anthropic.BetaToolUseBlock); ok {
				calls = append(calls, use)
			}
		}
		if len(params) > 0 {
			reply := anthropic.BetaMessageParam{OfAssistant: &anthropic.BetaAssistantMessageParam{Content: params}}
			if len(calls) == 0 {
				err = a.append(reply)
			} else {
				// Every tool call needs a result in the next message, so the two
				// are saved together.
				var results []anthropic.BetaContentBlockParamUnion
				var stop error
				if msg.StopReason == anthropic.BetaStopReasonToolUse {
					results, stop = a.runTools(ctx, calls)
				} else {
					// The last call can be cut off yet still parse, so run none.
					for _, c := range calls {
						results = append(results, anthropic.NewBetaToolResultBlock(c.ID,
							fmt.Sprintf("Not run: the response stopped early (%s). Try again with smaller steps.", msg.StopReason), true))
					}
				}
				err = errors.Join(a.append(reply, anthropic.NewBetaUserMessage(results...)), stop)
			}
			if err != nil {
				return err
			}
		}

		switch msg.StopReason {
		case anthropic.BetaStopReasonToolUse, anthropic.BetaStopReasonPauseTurn:
			continue
		case anthropic.BetaStopReasonMaxTokens:
			if len(calls) > 0 {
				continue
			}
			return errors.New("the answer reached the output limit; say \"continue\" or raise -max-tokens")
		case anthropic.BetaStopReasonModelContextWindowExceeded:
			return errors.New("the conversation no longer fits the context window; start a new one with /new")
		}
		return nil
	}
	return fmt.Errorf("stopped after %d steps; say \"continue\" to go on or raise -max-steps", a.MaxSteps)
}

func (a *Agent) request(ctx context.Context) (*anthropic.BetaMessage, error) {
	s := a.Session
	params := anthropic.BetaMessageNewParams{
		Model:     s.Model,
		MaxTokens: a.MaxTokens,
		// This marker caches the tools and system prompt; the request-level one
		// below moves along with the conversation.
		System:       []anthropic.BetaTextBlockParam{{Text: s.System, CacheControl: anthropic.NewBetaCacheControlEphemeralParam()}},
		CacheControl: anthropic.NewBetaCacheControlEphemeralParam(),
		Tools:        toolParams(a.Tools),
		OutputConfig: anthropic.BetaOutputConfigParam{Effort: anthropic.BetaOutputConfigEffort(a.Effort)},
		// Retry a refused request on another model.
		Fallbacks: anthropic.BetaFallbacksParamOfDefault(),
		// Summarize older context on the server when it gets long.
		ContextManagement: anthropic.BetaContextManagementConfigParam{
			Edits: []anthropic.BetaContextManagementConfigEditUnionParam{{OfCompact20260112: &anthropic.BetaCompact20260112EditParam{}}},
		},
		Betas: []anthropic.AnthropicBeta{
			anthropic.AnthropicBetaServerSideFallback2026_07_01,
			anthropic.AnthropicBetaCompact2026_01_12,
		},
	}
	if progressUpdates[s.Model] {
		params.Betas = append(params.Betas, anthropic.AnthropicBetaThinkingDisplayUpdates2026_08_18)
		params.Thinking.OfAdaptive = &anthropic.BetaThinkingConfigAdaptiveParam{Display: anthropic.BetaThinkingConfigAdaptiveDisplayUpdates}
	}
	for _, raw := range s.Messages {
		params.Messages = append(params.Messages, param.Override[anthropic.BetaMessageParam](raw))
	}

	stream := a.Client.Beta.Messages.NewStreaming(ctx, params)
	defer stream.Close()
	var msg anthropic.BetaMessage
	open := false // text has been written since the last newline
	endLine := func() {
		if open {
			fmt.Fprintln(a.Out)
			open = false
		}
	}
	defer endLine()
	done := false
	for stream.Next() {
		event := stream.Current()
		if err := msg.Accumulate(event); err != nil {
			return nil, fmt.Errorf("reading the response: %w", err)
		}
		switch event.Type {
		case "content_block_start":
			switch event.ContentBlock.Type {
			case "fallback":
				endLine()
				a.notice("a fallback model (%s) is answering", msg.Model)
			case "compaction":
				endLine()
				a.notice("summarizing earlier context")
			}
		case "content_block_delta":
			switch event.Delta.Type {
			case "text_delta":
				if event.Delta.Text != "" {
					fmt.Fprint(a.Out, Clean(event.Delta.Text))
					open = true
				}
			}
		case "content_block_stop":
			endLine()
			// Between tool calls the model reports progress in thinking blocks.
			if event.Index >= int64(len(msg.Content)) {
				continue // the block was cut off
			}
			if b := msg.Content[event.Index]; b.Type == "thinking" && strings.TrimSpace(b.Thinking) != "" {
				a.notice("%s", strings.TrimSpace(b.Thinking))
			}
		case "message_stop":
			done = true
		}
	}
	if err := stream.Err(); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !done {
		return nil, errors.New("the response ended early; try again")
	}
	return &msg, nil
}

// progressUpdates lists the models that accept the "updates" thinking display.
var progressUpdates = map[string]bool{
	"claude-fable-5": true, "claude-fable-5-1": true, "claude-fable-5-2": true,
	"claude-opus-5-5": true, "claude-opus-5-6": true,
	"claude-sonnet-5-5": true, "claude-sonnet-5-6": true,
}

// replayable drops what must not be sent back after a model declined partway
// through and a fallback took over: the first model's thinking and tool calls.
func replayable(blocks []anthropic.BetaContentBlockUnion) []anthropic.BetaContentBlockUnion {
	last := -1
	for i, b := range blocks {
		if b.Type == "fallback" {
			last = i
		}
	}
	var out []anthropic.BetaContentBlockUnion
	for i, b := range blocks {
		if i < last && b.Type != "text" && b.Type != "fallback" && b.Type != "compaction" {
			continue
		}
		out = append(out, b)
	}
	return out
}

type outcome struct {
	text  string
	isErr bool
}

// runTools returns one result per call, in order. The error is set when the
// user interrupted; the results are still complete.
func (a *Agent) runTools(ctx context.Context, uses []anthropic.BetaToolUseBlock) ([]anthropic.BetaContentBlockParamUnion, error) {
	outcomes := make([]outcome, len(uses))
	var wg sync.WaitGroup
	for i, use := range uses {
		if ctx.Err() != nil {
			outcomes[i] = outcome{"Not run: interrupted by the user", true}
			continue
		}
		raw := json.RawMessage(use.JSON.Input.Raw())
		if len(raw) == 0 {
			raw, _ = json.Marshal(use.Input)
		}
		// Planning can depend on earlier calls, such as an edit after a read.
		call, err := a.plan(use.Name, raw)
		if err != nil || !call.ReadOnly || call.Ask {
			wg.Wait()
			if err != nil {
				call, err = a.plan(use.Name, raw)
			}
		}
		if err != nil {
			a.notice("%s: %v", use.Name, err)
			outcomes[i] = outcome{err.Error(), true}
			continue
		}
		a.notice("%s", call.Summary)
		ok := a.allowed(ctx, call)
		if ctx.Err() != nil {
			outcomes[i] = outcome{"Not run: interrupted by the user", true}
			continue
		}
		if !ok {
			a.notice("denied")
			outcomes[i] = outcome{"The user did not allow this call. Do not try to get the same effect another way; ask what they want instead.", true}
			continue
		}
		run := func() {
			text, err := call.Run(ctx)
			if err != nil {
				a.notice("%s failed: %s", use.Name, firstLine(err.Error()))
				outcomes[i] = outcome{err.Error(), true}
				return
			}
			outcomes[i] = outcome{text, false}
		}
		if call.ReadOnly {
			wg.Go(run)
		} else {
			run()
		}
	}
	wg.Wait()
	results := make([]anthropic.BetaContentBlockParamUnion, len(uses))
	for i, o := range outcomes {
		results[i] = anthropic.NewBetaToolResultBlock(uses[i].ID, o.text, o.isErr)
	}
	return results, ctx.Err()
}

func (a *Agent) plan(name string, raw json.RawMessage) (*tools.Call, error) {
	for _, t := range a.Tools {
		if t.Name == name {
			return t.Plan(raw)
		}
	}
	return nil, fmt.Errorf("there is no tool named %q", name)
}

func (a *Agent) allowed(ctx context.Context, call *tools.Call) bool {
	if !call.Ask || (call.AlwaysKey != "" && a.always[call.AlwaysKey]) {
		return true
	}
	d := a.Approve(ctx, call)
	if d == AllowAlways && call.AlwaysKey != "" {
		if a.always == nil {
			a.always = map[string]bool{}
		}
		a.always[call.AlwaysKey] = true
	}
	return d != Deny
}

func (a *Agent) append(msgs ...anthropic.BetaMessageParam) error {
	for _, m := range msgs {
		raw, err := json.Marshal(m)
		if err != nil {
			return err
		}
		a.Session.Messages = append(a.Session.Messages, raw)
	}
	return a.save()
}

func (a *Agent) save() error {
	if a.Save == nil {
		return nil
	}
	if err := a.Save(a.Session); err != nil {
		return fmt.Errorf("saving the session: %w", err)
	}
	return nil
}

// count adds up every attempt, because the top-level numbers leave out
// compaction and declined attempts.
func (a *Agent) count(m *anthropic.BetaMessage) {
	if len(m.Usage.Iterations) == 0 {
		a.add(m.Usage.InputTokens, m.Usage.CacheReadInputTokens, m.Usage.CacheCreationInputTokens, m.Usage.OutputTokens)
	}
	for _, it := range m.Usage.Iterations {
		a.add(it.InputTokens, it.CacheReadInputTokens, it.CacheCreationInputTokens, it.OutputTokens)
	}
}

func (a *Agent) add(in, read, write, out int64) {
	a.Usage.Input += in
	a.Usage.CacheRead += read
	a.Usage.CacheWrite += write
	a.Usage.Output += out
}

var noticeMu sync.Mutex

func (a *Agent) notice(format string, args ...any) {
	noticeMu.Lock()
	defer noticeMu.Unlock()
	text := Clean(fmt.Sprintf(format, args...))
	fmt.Fprintf(a.Status, "  · %s\n", strings.ReplaceAll(text, "\n", "\n    "))
}

func firstLine(s string) string {
	s, _, _ = strings.Cut(s, "\n")
	return s
}

// Clean makes control characters visible, so that text from the model or a file
// cannot move the cursor and disguise what is on screen.
func Clean(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\n' || r == '\t':
			return r
		case r < 0x20, r >= 0x7f && r < 0xa0,
			r >= 0x202a && r <= 0x202e, r >= 0x2066 && r <= 0x2069: // text direction overrides
			return '\uFFFD'
		}
		return r
	}, s)
}

// StripThinking removes thinking from a saved history. It is needed when the
// tool definitions changed since, because the API then rejects those blocks.
func StripThinking(msgs []json.RawMessage) ([]json.RawMessage, error) {
	var out []json.RawMessage
	for _, raw := range msgs {
		var m struct {
			Role    string            `json:"role"`
			Content []json.RawMessage `json:"content"`
		}
		if err := json.Unmarshal(raw, &m); err != nil {
			return nil, err
		}
		var kept []json.RawMessage
		for _, b := range m.Content {
			var t struct {
				Type string `json:"type"`
			}
			if err := json.Unmarshal(b, &t); err != nil {
				return nil, err
			}
			if t.Type != "thinking" && t.Type != "redacted_thinking" {
				kept = append(kept, b)
			}
		}
		if len(kept) == 0 {
			continue
		}
		m.Content = kept
		b, err := json.Marshal(m)
		if err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, nil
}
