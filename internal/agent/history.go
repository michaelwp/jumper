package agent

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/anthropics/anthropic-sdk-go/v2"
)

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

// LastExchange returns the last message the user typed and what the model has
// said since. Either can be empty.
func LastExchange(msgs []json.RawMessage) (message, answer string) {
	for _, raw := range msgs {
		var m struct {
			Role    string `json:"role"`
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		}
		if json.Unmarshal(raw, &m) != nil {
			continue // this is only for showing
		}
		var texts []string
		for _, b := range m.Content {
			if b.Type == "text" && b.Text != "" {
				texts = append(texts, b.Text)
			}
		}
		text := strings.Join(texts, "\n")
		switch {
		case text == "":
		case m.Role == "user":
			message, answer = text, ""
		default:
			answer = strings.TrimPrefix(answer+"\n\n"+text, "\n\n")
		}
	}
	return message, answer
}
