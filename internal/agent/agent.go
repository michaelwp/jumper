// Package agent runs the loop between the model and the tools.
package agent

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sync"

	"github.com/anthropics/anthropic-sdk-go/v2"

	"jumper/internal/session"
	"jumper/internal/term"
	"jumper/internal/tools"
)

type Decision int

const (
	Deny Decision = iota
	Allow
	AllowAlways
)

// Note is the kind of a message, so that each can look different.
type Note int

const (
	NoteInfo     Note = iota
	NoteProgress      // the model says what it is doing
	NoteRead          // a tool that only reads
	NoteChange        // a tool that changes a file
	NoteCommand       // a command
	NoteError
)

// Approver asks the user about one tool call. It returns Deny when ctx ends.
type Approver func(ctx context.Context, call *tools.Call) Decision

type Agent struct {
	Client    anthropic.Client
	Session   *session.Session
	Tools     []tools.Tool
	Effort    string
	MaxTokens int64
	MaxSteps  int                          // model requests allowed for one user message
	Out       io.Writer                    // the model's answer
	Notify    func(kind Note, text string) // tool activity and other messages
	Approve   Approver
	// Preview, if set, is shown the calls that run without a question because
	// the user chose "always" before.
	Preview func(*tools.Call)
	Save    func(*session.Session) error
	// Working, if set, is told what the agent is busy with, and gets an empty
	// string when it is not busy or is about to write an answer or a question.
	Working func(label string)
	Usage   Usage

	always map[string]bool
}

// Turn sends one user message and runs tools until the model is done.
func (a *Agent) Turn(ctx context.Context, prompt string) error {
	defer a.working("")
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
			return fmt.Errorf("the model declined this request (%s); the exchange was removed from the conversation, but file changes already made remain", term.Clean(reason))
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

func (a *Agent) working(label string) {
	if a.Working != nil {
		a.Working(label)
	}
}

var noticeMu sync.Mutex

// notice passes on one message. The text cannot hold control characters.
func (a *Agent) notice(kind Note, format string, args ...any) {
	noticeMu.Lock()
	defer noticeMu.Unlock()
	a.Notify(kind, term.Clean(fmt.Sprintf(format, args...)))
}
