package cli

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

// screenAfter plays output on a one-line-at-a-time terminal and returns what
// is left on screen.
func screenAfter(s string) string {
	s = strings.NewReplacer("\x1b[2m", "", "\x1b[0m", "").Replace(s)
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		if j := strings.LastIndex(l, "\r\x1b[K"); j >= 0 {
			lines[i] = l[j+len("\r\x1b[K"):]
		}
	}
	return strings.Join(lines, "\n")
}

func TestProgressLeavesNothingBehind(t *testing.T) {
	var out bytes.Buffer
	p := newProgress(&out, func() int { return 80 })
	p.every = time.Millisecond
	w := p.writer(&out)
	write := func(s string) {
		if n, err := w.Write([]byte(s)); err != nil || n != len(s) {
			t.Errorf("wrote %d, %v", n, err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	p.show("Thinking")
	time.Sleep(10 * time.Millisecond)
	write("a notice\n")
	write("half a ") // nothing may be drawn on an unfinished line
	write("line\n")
	p.show("Running")
	time.Sleep(10 * time.Millisecond)
	p.show("")
	p.show("") // stopping twice is harmless
	size := out.Len()
	time.Sleep(10 * time.Millisecond)

	if out.Len() != size {
		t.Error("still drawing after it was stopped")
	}
	raw := out.String()
	for _, want := range []string{"Thinking 0s · Ctrl-C to stop", "Running 0s", "half a line\n"} {
		if !strings.Contains(raw, want) {
			t.Errorf("the output lacks %q", want)
		}
	}
	if got := screenAfter(raw); got != "a notice\nhalf a line\n" {
		t.Errorf("left on screen: %q", got)
	}
}

func TestProgressResumesAfterQuestion(t *testing.T) {
	var out bytes.Buffer
	p := newProgress(&out, func() int { return 80 })
	p.every = time.Millisecond
	if _, err := p.writer(&out).Write([]byte("Allow? ")); err != nil {
		t.Fatal(err)
	}
	p.show("Running")
	time.Sleep(10 * time.Millisecond)
	p.show("")
	if !strings.Contains(out.String(), "Running") {
		t.Error("not shown after a question")
	}
}

func TestProgressFitsTheWindow(t *testing.T) {
	for _, columns := range []int{0, 1, 12, 59, 200} {
		var out bytes.Buffer
		p := newProgress(&out, func() int { return columns })
		p.label, p.since = "Summarizing earlier context", time.Now()
		for i := range hops {
			out.Reset()
			p.draw(i)
			if n := len([]rune(screenAfter(out.String()))); n > 0 && n >= columns {
				t.Errorf("%d columns used of %d", n, columns)
			}
		}
	}
}

func TestElapsed(t *testing.T) {
	for d, want := range map[time.Duration]string{900 * time.Millisecond: "0s", 59 * time.Second: "59s", 125 * time.Second: "2m05s"} {
		if got := elapsed(d); got != want {
			t.Errorf("%s: %s", d, got)
		}
	}
}

func TestHopsKeepTheirWidth(t *testing.T) {
	for _, h := range hops {
		if len([]rune(h)) != len([]rune(hops[0])) {
			t.Errorf("%q would make the label jump", h)
		}
	}
}
