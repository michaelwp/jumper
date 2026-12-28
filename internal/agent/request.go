package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/packages/param"

	"jumper/internal/term"
	"jumper/internal/tools"
)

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

	a.working("Thinking")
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
			case "text":
				a.working("")
			case "thinking":
				a.working("Thinking")
			case "tool_use":
				a.working("Preparing the next step")
			case "fallback":
				endLine()
				a.notice(NoteInfo, "a fallback model (%s) is answering", msg.Model)
			case "compaction":
				endLine()
				a.working("Summarizing earlier context")
			}
		case "content_block_delta":
			if event.Delta.Type == "text_delta" && event.Delta.Text != "" {
				fmt.Fprint(a.Out, term.Clean(event.Delta.Text))
				open = true
			}
		case "content_block_stop":
			endLine()
			// Between tool calls the model reports progress in thinking blocks.
			if event.Index >= int64(len(msg.Content)) {
				continue // the block was cut off
			}
			if b := msg.Content[event.Index]; b.Type == "thinking" && strings.TrimSpace(b.Thinking) != "" {
				a.notice(NoteProgress, "%s", strings.TrimSpace(b.Thinking))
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
