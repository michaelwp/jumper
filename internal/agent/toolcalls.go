package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"github.com/anthropics/anthropic-sdk-go/v2"

	"jumper/internal/tools"
)

var kindNote = map[tools.Kind]Note{tools.Read: NoteRead, tools.Change: NoteChange, tools.Command: NoteCommand}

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
		if err != nil || call.Kind != tools.Read || call.Ask {
			wg.Wait()
			if err != nil {
				call, err = a.plan(use.Name, raw)
			}
		}
		if err != nil {
			a.notice(NoteError, "%s: %v", use.Name, err)
			outcomes[i] = outcome{err.Error(), true}
			continue
		}
		a.notice(kindNote[call.Kind], "%s", call.Summary)
		ok := a.allowed(ctx, call)
		if ctx.Err() != nil {
			outcomes[i] = outcome{"Not run: interrupted by the user", true}
			continue
		}
		if !ok {
			a.notice(NoteInfo, "denied")
			outcomes[i] = outcome{"The user did not allow this call. Do not try to get the same effect another way; ask what they want instead.", true}
			continue
		}
		a.working("Running")
		run := func() {
			text, err := call.Run(ctx)
			if err != nil {
				a.notice(NoteError, "%s failed: %s", use.Name, firstLine(err.Error()))
				outcomes[i] = outcome{err.Error(), true}
				return
			}
			outcomes[i] = outcome{text, false}
		}
		if call.Kind == tools.Read {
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
	if !call.Ask {
		return true
	}
	if call.AlwaysKey != "" && a.always[call.AlwaysKey] {
		if a.Preview != nil {
			a.Preview(call)
		}
		return true
	}
	a.working("")
	d := a.Approve(ctx, call)
	if d == AllowAlways && call.AlwaysKey != "" {
		if a.always == nil {
			a.always = map[string]bool{}
		}
		a.always[call.AlwaysKey] = true
	}
	return d != Deny
}

func firstLine(s string) string {
	s, _, _ = strings.Cut(s, "\n")
	return s
}

// SetAlways replaces the "always" answers with the given AlwaysKeys.
func (a *Agent) SetAlways(keys []string) {
	a.always = map[string]bool{}
	for _, k := range keys {
		a.always[k] = true
	}
}
