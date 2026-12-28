// Package tools implements the tools the model can call.
package tools

import (
	"context"
	"encoding/json"
)

// Tool is one capability offered to the model.
type Tool struct {
	Name        string
	Description string
	Properties  map[string]any
	Required    []string

	// Plan validates raw input and says what running it would do. It must have
	// no side effects, because it runs before the user has approved anything.
	Plan func(raw json.RawMessage) (*Call, error)
}

// Kind says what a call can do. The zero value is the one to be most careful with.
type Kind int

const (
	Command Kind = iota // runs a program
	Change              // changes a file
	Read                // changes nothing, so it can run together with other reads
)

// Call is a validated tool call, ready to be approved and run.
type Call struct {
	Summary string // one line, always shown
	Detail  string // shown when asking for approval
	Kind    Kind
	Ask     bool // needs the user's approval
	// AlwaysKey identifies what "always allow" would cover. Empty means the
	// call must be approved individually every time.
	AlwaysKey string
	Run       func(ctx context.Context) (string, error)
}

// All returns every tool, in a fixed order so the prompt cache stays valid.
func (e *Env) All() []Tool {
	return []Tool{e.readFile(), e.writeFile(), e.editFile(), e.glob(), e.grep(), e.bash()}
}
