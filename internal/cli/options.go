package cli

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
)

const defaultModel = "claude-opus-5-6"

type options struct {
	prompt    string
	model     string // empty means the default, or the resumed session's
	effort    string
	maxTokens int64
	maxSteps  int
	yes       bool
	cont      bool
	resume    string
}

func parseOptions(args []string) (options, error) {
	var o options
	fs := flag.NewFlagSet("jumper", flag.ContinueOnError)
	fs.StringVar(&o.prompt, "p", "", "run one `prompt`, print the answer and exit")
	fs.StringVar(&o.model, "model", "", "model `id` (default "+defaultModel+", or the resumed session's)")
	fs.StringVar(&o.effort, "effort", "medium", "low, medium, high, xhigh or max")
	fs.Int64Var(&o.maxTokens, "max-tokens", 128000, "output limit for each response")
	fs.IntVar(&o.maxSteps, "max-steps", 100, "model requests allowed for each message")
	fs.BoolVar(&o.yes, "yes", false, "run every tool without asking (only in a sandbox)")
	fs.BoolVar(&o.cont, "continue", false, "resume the latest session in this directory")
	fs.StringVar(&o.resume, "resume", "", "resume the session with this `id`")
	fs.SetOutput(io.Discard) // the caller reports errors
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fs.SetOutput(os.Stderr)
			fs.Usage()
		}
		return o, err
	}
	switch {
	case fs.NArg() > 0:
		return o, fmt.Errorf("unexpected argument %q; use -p for a prompt", fs.Arg(0))
	case !slices.Contains([]string{"low", "medium", "high", "xhigh", "max"}, o.effort):
		return o, fmt.Errorf("invalid effort %q", o.effort)
	case o.cont && o.resume != "":
		return o, errors.New("use either -continue or -resume")
	}
	return o, nil
}
