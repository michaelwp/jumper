package cli

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"jumper/internal/settings"
)

type options struct {
	settings.Settings        // Model is empty unless -model was given
	defaultModel      string // for new sessions
	prompt            string
	cont              bool
	resume            string
	version           bool
}

// parseOptions reads the command line. Flags go before the saved settings.
func parseOptions(args []string, saved settings.Settings) (options, error) {
	o := options{Settings: saved.WithDefaults()}
	o.defaultModel, o.Model = o.Model, ""
	var yes bool
	fs := flag.NewFlagSet("jumper", flag.ContinueOnError)
	fs.StringVar(&o.prompt, "p", "", "run one `prompt`, print the answer and exit")
	fs.StringVar(&o.Model, "model", "", "model `id` (default "+o.defaultModel+", or the resumed session's)")
	fs.StringVar(&o.Effort, "effort", o.Effort, "low, medium, high, xhigh or max")
	fs.Int64Var(&o.MaxTokens, "max-tokens", o.MaxTokens, "output limit for each response")
	fs.IntVar(&o.MaxSteps, "max-steps", o.MaxSteps, "model requests allowed for each message")
	fs.StringVar(&o.Confirm, "confirm", o.Confirm, "when to ask first: ask (always), edits (not for file changes here) or never")
	fs.BoolVar(&yes, "yes", false, "the same as -confirm never (only in a sandbox)")
	fs.BoolVar(&o.cont, "continue", false, "resume the latest session in this directory")
	fs.StringVar(&o.resume, "resume", "", "resume the session with this `id`")
	fs.BoolVar(&o.version, "version", false, "print the version and exit")
	fs.SetOutput(io.Discard) // the caller reports errors
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fs.SetOutput(os.Stderr)
			fs.Usage()
		}
		return o, err
	}
	if yes {
		o.Confirm = settings.ConfirmNever
	}
	switch {
	case fs.NArg() > 0:
		return o, fmt.Errorf("unexpected argument %q; use -p for a prompt", fs.Arg(0))
	case o.cont && o.resume != "":
		return o, errors.New("use either -continue or -resume")
	case o.MaxSteps < 1 || o.MaxTokens < 1:
		return o, errors.New("-max-steps and -max-tokens must be above 0")
	}
	return o, o.Check()
}
