package agent

import (
	"github.com/anthropics/anthropic-sdk-go/v2"
)

type Usage struct{ Input, CacheRead, CacheWrite, Output int64 }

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
