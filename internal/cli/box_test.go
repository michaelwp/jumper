package cli

import (
	"context"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"jumper/internal/agent"
	"jumper/internal/tools"
)

type boxTest struct {
	*box
	term *fakeTerm
	keys *io.PipeWriter
}

func openBox(t *testing.T, columns, rows int) *boxTest {
	t.Helper()
	r, w := io.Pipe()
	f := newFakeTerm(t, columns, rows)
	b := &boxTest{newBox(r, f, f.size), f, w}
	if err := b.open(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { b.close(); w.Close() })
	return b
}

func (b *boxTest) typeKeys(s string) {
	if _, err := io.WriteString(b.keys, s); err != nil {
		b.term.t.Error(err)
	}
}

// wait waits for text to be on screen.
func (b *boxTest) wait(want string) {
	b.term.t.Helper()
	for range 200 {
		if strings.Contains(b.term.text(), want) {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	b.term.t.Fatalf("%q did not appear:\n%s", want, b.term.text())
}

func TestBoxFramesOutput(t *testing.T) {
	b := openBox(t, 40, 20)
	b.typeKeys("draft")
	b.wait("> draft")
	for _, s := range []string{
		"hello", " world, this is a long line that has to wrap somewhere\n", "\tindented\n",
		"宽宽宽宽宽宽宽宽宽宽宽宽宽宽宽宽宽宽宽宽宽 wide\n", "e\u0301 combining\n",
		strings.Repeat("x", 100), "\n\n", "\x1b[32m+ green " + strings.Repeat("word ", 20) + "\x1b[0m\n", "unfinished",
	} {
		fmt.Fprint(b, s)
		b.term.checkFrame()
	}
	got := b.term.text()
	for _, want := range []string{"│ hello world, this is a long line", "│ that has to wrap somewhere", "│     indented", "│ unfinished", "│ > draft"} {
		if !strings.Contains(got, want) {
			t.Errorf("%q is missing:\n%s", want, got)
		}
	}
	b.close()
	if got := b.term.text(); !strings.HasSuffix(got, "╯") || strings.Contains(got, "> draft") {
		t.Errorf("not closed:\n%s", got)
	}
	b.term.checkFrame()
}

// Text must look the same however it is cut into pieces while streaming.
func TestBoxStreaming(t *testing.T) {
	text := "The quick brown fox jumps over the lazy dog.\n\n    indented code that is quite a bit longer than one row\nend"
	whole, pieces := openBox(t, 40, 20), openBox(t, 40, 20)
	fmt.Fprint(whole, text)
	for _, r := range text {
		fmt.Fprint(pieces, string(r))
	}
	if a, b := whole.term.text(), pieces.term.text(); a != b {
		t.Errorf("whole:\n%s\nin pieces:\n%s", a, b)
	}
}

func TestBoxScrolls(t *testing.T) {
	b := openBox(t, 40, 14)
	for i := range 50 {
		fmt.Fprintf(b, "line %d\n", i)
	}
	b.term.checkFrame()
	all := strings.Join(b.term.history, "\n") + b.term.text()
	for i := range 50 {
		if n := strings.Count(all, fmt.Sprintf("│ line %d ", i)); n != 1 {
			t.Errorf("line %d was printed %d times", i, n)
		}
	}
}

func TestBoxResize(t *testing.T) {
	b := openBox(t, 80, 24)
	for i := range 30 {
		fmt.Fprintf(b, "line %d %s\n", i, strings.Repeat("word ", 12))
	}
	fmt.Fprint(b, "unfinished "+strings.Repeat("text ", 20))
	for _, size := range [][2]int{{50, 24}, {120, 40}, {41, 14}, {20, 6}, {80, 24}} {
		b.term.resize(size[0], size[1])
		b.mu.Lock()
		b.redraw()
		b.mu.Unlock()
		b.term.checkFrame()
		fmt.Fprint(b, "more ")
		b.term.checkFrame()
	}
	b.wait("line 29")
}

func TestBoxPrompt(t *testing.T) {
	b := openBox(t, 40, 20)
	b.typeKeys("helo\x1b[Dl\x1b[F \x1b[200~two\r\nlines\x1b[201~\r")
	if s, ok := b.prompt(); !ok || s != "hello two\nlines" {
		t.Fatalf("%q %v", s, ok)
	}
	b.wait("│   lines")
	b.term.checkFrame()

	b.typeKeys("\x1b[A\r") // the last message again
	if s, _ := b.prompt(); s != "hello two\nlines" {
		t.Errorf("history gave %q", s)
	}
	b.typeKeys("junk\x03\x03") // clear, then quit
	if _, ok := b.prompt(); ok {
		t.Error("did not quit")
	}
}

func TestBoxLongInput(t *testing.T) {
	b := openBox(t, 40, 14)
	b.typeKeys(strings.Repeat("宽ab", 100))
	b.typeKeys("END")
	b.wait("END")
	b.term.checkFrame()
	b.typeKeys("\x01START")
	b.wait("> START")
	b.term.checkFrame()
}

func TestBoxInterrupt(t *testing.T) {
	b := openBox(t, 60, 20)
	ctx, stop := b.interruptible()
	b.working("Thinking")
	b.wait("Thinking")
	b.typeKeys("next one\r")
	b.wait("waiting: next one")
	b.term.checkFrame()
	b.typeKeys("\x03")
	select {
	case <-ctx.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("not interrupted")
	}
	stop()
	b.working("")
	b.wait("│ > next one") // given back for editing
	if strings.Contains(b.term.text(), "Thinking") {
		t.Error("still looks busy")
	}
}

func TestBoxApprove(t *testing.T) {
	b := openBox(t, 60, 24)
	call := &tools.Call{Detail: "- old\n+ new\x1b[2J\n", AlwaysKey: "this"}
	ask := func(ctx context.Context) chan agent.Decision {
		got := make(chan agent.Decision, 1)
		go func() { got <- b.approve(ctx, call) }()
		b.wait("│ ? ")
		return got
	}
	b.typeKeys("y") // typed before the question
	b.wait("> y")
	got := ask(context.Background())
	b.term.checkFrame()
	b.typeKeys("\r") // must not send the y
	b.typeKeys("what\r")
	select {
	case d := <-got:
		t.Fatalf("decided %v without an answer", d)
	case <-time.After(50 * time.Millisecond):
	}
	b.typeKeys("a\r")
	if d := <-got; d != agent.AllowAlways {
		t.Errorf("got %v", d)
	}
	b.wait("│ > y") // the message is still there
	if s := b.term.text(); !strings.Contains(s, "│ - old") || !strings.Contains(s, "│ + new\uFFFD[2J") {
		t.Errorf("the change is not shown:\n%s", s)
	}

	ctx, cancel := context.WithCancel(context.Background())
	got = ask(ctx)
	cancel()
	if d := <-got; d != agent.Deny {
		t.Errorf("got %v after an interrupt", d)
	}
}

func TestBoxWelcome(t *testing.T) {
	b := openBox(t, 80, 50)
	b.welcome(true, "ask")
	b.term.checkFrame()
	b.wait("▟██▙•")
	b.wait("Welcome!")
	if n := strings.Count(b.term.text(), "▟██▙•"); n != 1 {
		t.Errorf("%d fleas", n)
	}
}

func TestBoxLosesTerminal(t *testing.T) {
	b := openBox(t, 40, 20)
	ctx, stop := b.interruptible()
	defer stop()
	if err := b.keys.Close(); err != nil {
		t.Fatal(err)
	}
	<-ctx.Done()
	if _, ok := b.prompt(); ok {
		t.Error("goes on without a terminal")
	}
}
