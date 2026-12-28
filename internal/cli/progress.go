package cli

import (
	"fmt"
	"io"
	"sync"
	"time"
)

// hops is a small flea going back and forth. It turns around at the ends.
var hops = []string{
	"▟▙.      ", "  ▀▛'    ", "    ▟▙.  ", "      ▀▛'",
	"      .▟▙", "    '▜▀  ", "  .▟▙    ", "'▜▀      ",
}

const (
	hopTime     = 130 * time.Millisecond
	hintColumns = 60 // narrower windows get no Ctrl-C hint
)

// progress animates the last line of the terminal while the agent is busy.
// Everything else written to that terminal must go through writer, so that the
// animation is cleared first and never ends up inside other text.
type progress struct {
	out     io.Writer
	columns func() int
	every   time.Duration

	mu      sync.Mutex
	label   string // empty when idle
	since   time.Time
	stop    chan struct{}
	drawn   bool // the animation is on screen
	midLine bool // other text was written and its line is not finished
}

func newProgress(out io.Writer, columns func() int) *progress {
	return &progress{out: out, columns: columns, every: hopTime}
}

// show starts the animation, or changes its label. An empty label stops it.
func (p *progress) show(label string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if label == p.label {
		return
	}
	p.label, p.since = label, time.Now()
	if label == "" {
		close(p.stop)
		p.stop = nil
		p.clear()
		return
	}
	// The cursor is at the start of a line now: after a question, the user's
	// Enter moved it there without passing through writer.
	p.midLine = false
	if p.stop == nil {
		p.stop = make(chan struct{})
		go p.animate(p.stop)
	}
}

func (p *progress) animate(stop <-chan struct{}) {
	tick := time.NewTicker(p.every)
	defer tick.Stop()
	for i := 0; ; i++ {
		select {
		case <-stop:
			return
		case <-tick.C:
		}
		p.mu.Lock()
		// show may have stopped this animation while it waited for the lock.
		if p.stop == stop && !p.midLine {
			p.draw(i)
		}
		p.mu.Unlock()
	}
}

func (p *progress) draw(i int) {
	columns := p.columns()
	line := "  " + statusLine(i, p.label, time.Since(p.since), columns)
	// A line that wraps could not be cleared again.
	if r := []rune(line); len(r) >= columns {
		line = string(r[:max(columns-1, 0)])
	}
	fmt.Fprintf(p.out, "\r\x1b[K\x1b[2m%s\x1b[0m", line)
	p.drawn = true
}

// statusLine says what the agent is doing and for how long.
func statusLine(i int, label string, busy time.Duration, columns int) string {
	line := fmt.Sprintf("%s  %s %s", hops[i%len(hops)], label, elapsed(busy))
	if columns >= hintColumns {
		line += " · Ctrl-C to stop"
	}
	return line
}

func (p *progress) clear() {
	if p.drawn {
		fmt.Fprint(p.out, "\r\x1b[K")
		p.drawn = false
	}
}

func elapsed(d time.Duration) string {
	s := int(d.Seconds())
	if s < 60 {
		return fmt.Sprintf("%ds", s)
	}
	return fmt.Sprintf("%dm%02ds", s/60, s%60)
}

// writer returns a writer to w, which must be the same terminal.
func (p *progress) writer(w io.Writer) io.Writer { return progressWriter{p, w} }

type progressWriter struct {
	p *progress
	w io.Writer
}

func (w progressWriter) Write(b []byte) (int, error) {
	if len(b) == 0 {
		return 0, nil
	}
	w.p.mu.Lock()
	defer w.p.mu.Unlock()
	w.p.clear()
	w.p.midLine = b[len(b)-1] != '\n'
	return w.w.Write(b)
}
