package tools

import (
	"fmt"
	"io"
	"strings"
	"sync"
)

const maxOutput = 30_000

// capped keeps the beginning and end of what is written to it, so a runaway
// command cannot exhaust memory or the context window.
type capped struct {
	mu         sync.Mutex
	head, tail []byte
	dropped    int
}

func (c *capped) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := len(p)
	if room := maxOutput/2 - len(c.head); room > 0 {
		take := min(room, len(p))
		c.head = append(c.head, p[:take]...)
		p = p[take:]
	}
	c.tail = append(c.tail, p...)
	if extra := len(c.tail) - maxOutput/2; extra > 0 {
		c.dropped += extra
		c.tail = append(c.tail[:0], c.tail[extra:]...)
	}
	return n, nil
}

func (c *capped) String() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	s := string(c.head) + string(c.tail)
	if c.dropped > 0 {
		s = fmt.Sprintf("%s\n[... %d bytes omitted ...]\n%s", c.head, c.dropped, c.tail)
	}
	return strings.ToValidUTF8(s, "\uFFFD")
}

var _ io.Writer = (*capped)(nil)

func outsideNote(inside bool) string {
	if inside {
		return ""
	}
	return "! This path is outside the working directory.\n"
}

func prefixLines(prefix, s string) string {
	if s == "" {
		return ""
	}
	return prefix + strings.ReplaceAll(strings.TrimSuffix(s, "\n"), "\n", "\n"+prefix) + "\n"
}

// diff shows a change to part of a file: removed lines start with "- ", new
// ones with "+ ", and lines that stay at the start and end with two spaces.
func diff(before, after string) string {
	a, b := splitLines(before), splitLines(after)
	start := 0
	for start < min(len(a), len(b)) && a[start] == b[start] {
		start++
	}
	end := 0
	for end < min(len(a), len(b))-start && a[len(a)-1-end] == b[len(b)-1-end] {
		end++
	}
	if start == len(a) && start == len(b) {
		// Only the last line break differs, which this would not show.
		start, end = 0, 0
	}
	var out strings.Builder
	write := func(prefix string, lines []string) {
		for _, l := range lines {
			out.WriteString(prefix + l + "\n")
		}
	}
	write("  ", a[:start])
	write("- ", a[start:len(a)-end])
	write("+ ", b[start:len(b)-end])
	write("  ", a[len(a)-end:])
	return out.String()
}

func splitLines(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(s, "\n"), "\n")
}
