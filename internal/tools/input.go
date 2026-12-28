package tools

import (
	"bytes"
	"encoding/json"
	"fmt"
)

// decode parses tool input strictly. Input is streamed without server-side
// validation, so it can be malformed or incomplete.
func decode(raw json.RawMessage, required []string, dst any) error {
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(raw, &keys); err != nil {
		return fmt.Errorf("input is not a valid JSON object: %w", err)
	}
	for _, k := range required {
		if v, ok := keys[k]; !ok || string(v) == "null" {
			return fmt.Errorf("missing required parameter %q", k)
		}
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return fmt.Errorf("invalid input: %w", err)
	}
	return nil
}

func str(desc string) map[string]any {
	return map[string]any{"type": "string", "description": desc}
}

func integer(desc string) map[string]any {
	return map[string]any{"type": "integer", "description": desc}
}

func boolean(desc string) map[string]any {
	return map[string]any{"type": "boolean", "description": desc}
}
