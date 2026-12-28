package cli

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"jumper/internal/agent"
	"jumper/internal/tools"
)

const (
	boxColumns = 40 // smaller terminals get the plain console
	boxRows    = 14
	keepLines  = 1000 // finished lines kept for drawing again after a resize
	tabWidth   = 4
)

// box is a console that draws a frame around the whole session.
//
// Finished rows are printed once and scroll away like any other output. Below
// them is the live part, which is erased and drawn again on every change: the
// unfinished line, what the agent is doing, the input and the bottom border.
type box struct {
	in       io.Reader
	out      io.Writer
	size     func() (columns, rows int)
	raw      func() (restore func(), err error)
	answerTo io.Writer // nil to show answers in the frame

	mu       sync.Mutex
	opened   bool
	restore  func()
	done     chan struct{}
	columns  int
	rows     int
	cursor   int      // row of the cursor in the live part
	finished []string // lines, before wrapping
	line     string   // the unfinished line
	partial  string   // the part of it that is not printed yet
	art      []string // shown in place of the unfinished line

	label string // what the agent is doing, or empty
	since time.Time
	hop   int

	input  editor
	menu   *menu         // the open question, shown in place of the input
	typed  time.Time     // of the last key
	queue  []string      // messages waiting for their turn
	ready  chan struct{} // signals a new message, answer or quit
	quit   bool
	cancel context.CancelFunc // stops the current turn
}

func newBox(in io.Reader, out io.Writer, size func() (int, int)) *box {
	return &box{in: in, out: out, size: size, ready: make(chan struct{}, 1), done: make(chan struct{})}
}

func (b *box) style() screen { return screen{columns: b.inner(), rows: b.rows, color: true} }
func (b *box) inner() int    { return max(b.columns-4, 1) }

func (b *box) open() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.raw != nil {
		restore, err := b.raw()
		if err != nil {
			return err
		}
		b.restore = restore
	}
	b.opened = true
	b.columns, b.rows = b.size()
	fmt.Fprint(b.out, "\x1b[?2004h"+b.top()+"\r\n") // pastes are marked as such
	b.draw(nil)

	signals := make(chan os.Signal, 4)
	signal.Notify(signals, syscall.SIGWINCH, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	go b.watch(signals)
	go b.read()
	return nil
}

// close finishes the frame and gives the terminal back.
func (b *box) close() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.opened {
		return
	}
	b.label, b.art, b.queue = "", nil, nil
	var last []string
	if b.partial != "" {
		last = append(last, b.partial)
	}
	b.partial = ""
	b.opened = false // leaves the input out
	b.draw(last)
	fmt.Fprint(b.out, "\r\n\x1b[?2004l")
	close(b.done)
	if b.restore != nil {
		b.restore()
	}
}

func (b *box) watch(signals chan os.Signal) {
	defer signal.Stop(signals)
	tick := time.NewTicker(hopTime)
	defer tick.Stop()
	for {
		select {
		case <-b.done:
			return
		case <-tick.C:
			b.mu.Lock()
			if b.opened && b.label != "" {
				b.hop++
				b.draw(nil)
			}
			b.mu.Unlock()
		case s := <-signals:
			switch s {
			case syscall.SIGWINCH:
				b.mu.Lock()
				b.redraw()
				b.mu.Unlock()
			case syscall.SIGINT:
				b.press(key{kind: keyInterrupt})
			default:
				b.terminate()
			}
		}
	}
}

// terminate gives the terminal back before the program is stopped from outside.
func (b *box) terminate() {
	b.close()
	os.Exit(1)
}

func (b *box) read() {
	var keys keyReader
	buf := make([]byte, 4096)
	for {
		n, err := b.in.Read(buf)
		for _, k := range keys.feed(buf[:n]) {
			b.press(k)
		}
		if err != nil { // the terminal is gone
			b.mu.Lock()
			b.stop()
			b.leave()
			b.mu.Unlock()
			return
		}
	}
}

func (b *box) signal() {
	select {
	case b.ready <- struct{}{}:
	default:
	}
}

// stop interrupts the current turn, if there is one.
func (b *box) stop() bool {
	if b.cancel == nil {
		return false
	}
	b.cancel()
	return true
}

func (b *box) press(k key) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.opened {
		return
	}
	last := b.typed
	b.typed = time.Now()
	if m := b.menu; m != nil && k.kind != keyInterrupt && k.kind != keyEOF && k.kind != keyRedraw {
		if last.Before(m.since) {
			last = m.since
		}
		m.armed = m.armed || b.typed.Sub(last) >= calm
		if m.armed {
			if m.press(k) {
				m.answer <- m.options[m.selected]
				b.menu = nil
			}
			b.draw(nil)
			return
		}
		if k.kind == keyUp || k.kind == keyDown {
			return // more likely meant for the menu than for earlier messages
		}
	}
	switch k.kind {
	case keyEnter:
		if text := strings.TrimSpace(b.input.take()); text != "" {
			b.queue = append(b.queue, text)
			b.signal()
		}
	case keyInterrupt:
		switch {
		case b.stop():
			// Waiting messages were meant to follow the stopped one, so give
			// them back for editing.
			if e := &b.input; len(b.queue) > 0 {
				e.pos = 0
				e.insert(strings.Join(b.queue, "\n") + "\n")
				e.pos = len(e.text)
				b.queue = nil
			}
		case len(b.input.text) > 0 && b.menu == nil:
			b.input.set(nil)
		default:
			b.leave()
		}
	case keyEOF:
		if len(b.input.text) > 0 && b.menu == nil {
			b.input.apply(key{kind: keyDelete})
		} else if b.cancel == nil {
			b.leave()
		}
	case keyRedraw:
		b.redraw()
		return
	default:
		b.input.apply(k)
	}
	b.draw(nil)
}

// leave quits, also from a question.
func (b *box) leave() {
	b.quit = true
	if b.menu != nil {
		close(b.menu.answer)
		b.menu = nil
	}
	b.signal()
}

func (b *box) prompt() (string, bool) {
	for {
		b.mu.Lock()
		if b.quit {
			b.mu.Unlock()
			return "", false
		}
		if len(b.queue) > 0 {
			text := b.queue[0]
			b.queue = b.queue[1:]
			s, lines := b.style(), strings.Split(text, "\n")
			for i, l := range lines {
				lines[i] = s.paint(colorUser, l)
			}
			b.print("\n" + s.paint(colorUser, "> ") + strings.Join(lines, "\n  ") + "\n\n")
			b.mu.Unlock()
			return text, true
		}
		b.mu.Unlock()
		<-b.ready
	}
}

func (b *box) approve(ctx context.Context, call *tools.Call) agent.Decision {
	fmt.Fprint(b, b.colors().detail(call))
	if picked, ok := b.ask(ctx, question(call), choices(call)); ok {
		return picked.decision
	}
	return agent.Deny
}

func (b *box) ask(ctx context.Context, title string, options []choice) (choice, bool) {
	m := newMenu(title, options)
	b.mu.Lock()
	if b.quit {
		b.mu.Unlock()
		return choice{}, false
	}
	b.menu = m
	b.draw(nil)
	b.mu.Unlock()

	var picked choice
	ok := false
	select {
	case <-ctx.Done():
	case picked, ok = <-m.answer:
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.menu = nil
	if !ok || ctx.Err() != nil {
		b.draw(nil)
		return choice{}, false
	}
	name, _, _ := strings.Cut(picked.text, ",")
	b.print("  " + title + " " + b.style().paint(picked.color, name) + "\n")
	return picked, true
}

func (b *box) preview(call *tools.Call) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.print(b.style().preview(call))
}

func (b *box) working(label string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.opened && label != b.label {
		b.label, b.since = label, time.Now()
		b.draw(nil)
	}
}

func (b *box) welcome(signedIn bool, confirm string) {
	b.mu.Lock()
	s := b.style()
	b.mu.Unlock()
	welcome(b, s, signedIn, confirm, func(lines []string) {
		b.mu.Lock()
		b.art = lines
		if lines != nil { // otherwise the finished banner is printed right away
			b.draw(nil)
		}
		b.mu.Unlock()
		if lines != nil {
			time.Sleep(frameTime)
		}
	})
}

func (b *box) interruptible() (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(context.Background())
	b.mu.Lock()
	defer b.mu.Unlock()
	b.cancel = cancel
	if b.quit {
		cancel()
	}
	return ctx, func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		b.cancel = nil
		cancel()
	}
}

func (b *box) colorAnswers() bool { return b.answerTo == nil }
func (b *box) status() io.Writer  { return b }
func (b *box) colors() screen     { return screen{color: true} }

func (b *box) answers() io.Writer {
	if b.answerTo != nil {
		return b.answerTo
	}
	return b
}

// Write shows text in the frame. The only escape sequences it may hold are
// colors.
func (b *box) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.print(string(p))
	return len(p), nil
}

func (b *box) print(s string) {
	s = strings.ReplaceAll(s, "\t", strings.Repeat(" ", tabWidth))
	var rows []string
	for s != "" {
		text, rest, ended := strings.Cut(s, "\n")
		s = rest
		b.line += text
		b.partial += text
		for {
			row, rest, wrapped := wrapOnce(b.partial, b.inner())
			if !wrapped {
				break
			}
			rows = append(rows, row)
			b.partial = rest
		}
		if ended {
			rows = append(rows, b.partial)
			b.finished = append(b.finished, b.line)
			b.line, b.partial = "", ""
		}
	}
	if extra := len(b.finished) - keepLines; extra > 0 {
		b.finished = append([]string(nil), b.finished[extra:]...)
	}
	b.draw(rows)
}

func (b *box) top() string {
	title := " jumper "
	return "\x1b[" + colorFrame + "m╭─" + title + strings.Repeat("─", max(b.columns-3-len(title), 0)) + "╮" + reset
}

func (b *box) rule(left, right string) string {
	return "\x1b[" + colorFrame + "m" + left + strings.Repeat("─", max(b.columns-2, 0)) + right + reset
}

// side puts a row between the borders. The right one is placed by column, so
// it stays straight even if a terminal disagrees about the width of a character.
func (b *box) side(row string) string {
	edge := "\x1b[" + colorFrame + "m│" + reset
	return edge + " " + row + reset + fmt.Sprintf("\x1b[%dG", b.columns) + edge
}

// draw prints finished rows and draws the live part again below them.
func (b *box) draw(finished []string) {
	live, row, column := b.live()
	if limit := b.rows - 1; limit > 0 && len(live) > limit { // a small window
		cut := min(len(live)-limit, row)
		live, row = live[cut:], row-cut
	}
	var w bytes.Buffer
	w.WriteString("\x1b[?2026h\x1b[?25l") // show it all at once, without the cursor
	if b.cursor > 0 {
		fmt.Fprintf(&w, "\x1b[%dA", b.cursor)
	}
	w.WriteString("\r\x1b[J")
	for _, r := range finished {
		w.WriteString(b.side(r) + "\r\n")
	}
	w.WriteString(strings.Join(live, "\r\n"))
	if up := len(live) - 1 - row; up > 0 {
		fmt.Fprintf(&w, "\x1b[%dA", up)
	}
	fmt.Fprintf(&w, "\x1b[%dG\x1b[?25h\x1b[?2026l", column+1)
	b.cursor = row
	_, _ = b.out.Write(w.Bytes())
}

// live returns the rows of the live part and the place of the cursor in it.
func (b *box) live() (rows []string, row, column int) {
	s := b.style()
	add := func(text string) { rows = append(rows, b.side(text)) }
	if b.art != nil {
		for _, l := range b.art {
			add(l)
		}
	} else if b.partial != "" {
		add(b.partial)
	}
	if b.opened {
		if b.label != "" {
			add(s.paint(colorFlea, truncate(statusLine(b.hop, b.label, time.Since(b.since), b.inner()), b.inner())))
		}
		rows = append(rows, b.rule("├", "┤"))
		for i, q := range b.queue {
			if i == 2 {
				add(s.paint(colorQuiet, fmt.Sprintf("  ... %d more waiting", len(b.queue)-i)))
				break
			}
			first, _, _ := strings.Cut(q, "\n")
			add(s.paint(colorQuiet, truncate("waiting: "+first, b.inner())))
		}
		if b.menu != nil {
			if len(b.input.text) > 0 {
				first, _, _ := strings.Cut(string(b.input.text), "\n")
				add(s.paint(colorQuiet, truncate("your message: "+first, b.inner())))
			}
			menu, at := b.menu.rows(s)
			row, column = len(rows)+len(menu)-1, 2+at
			for _, l := range menu {
				add(l)
			}
			return append(rows, b.rule("╰", "╯")), row, column
		}
		const mark = "> "
		text, at, col := b.input.layout(b.inner() - len(mark))
		// Show the part of a long message around the cursor.
		visible := max(b.rows/3, 1)
		from := max(min(at-visible/2, len(text)-visible), 0)
		for i := from; i < min(from+visible, len(text)); i++ {
			if i == at {
				row, column = len(rows), 2+len(mark)+col
			}
			if i == 0 {
				add(s.paint(colorUser, mark) + text[i])
			} else {
				add("  " + text[i])
			}
		}
	}
	rows = append(rows, b.rule("╰", "╯"))
	if !b.opened {
		row, column = len(rows)-1, 0
	}
	return rows, row, column
}

// redraw starts over on a clear screen, with as many of the last lines as fit.
func (b *box) redraw() {
	if !b.opened {
		return
	}
	b.columns, b.rows = b.size()
	b.partial = b.line
	var tail []string
	for {
		row, rest, wrapped := wrapOnce(b.partial, b.inner())
		if !wrapped {
			break
		}
		tail = append(tail, row)
		b.partial = rest
	}
	live, _, _ := b.live()
	room := b.rows - len(live) - 1 // the top border
	for i := len(b.finished) - 1; i >= 0 && len(tail) < room; i-- {
		tail = append(wrap(b.finished[i], b.inner()), tail...)
	}
	tail = tail[min(max(len(tail)-room, 0), len(tail)):]
	if room < 0 {
		tail = nil
	}
	fmt.Fprint(b.out, "\x1b[2J\x1b[H"+b.top()+"\r\n")
	b.cursor = 0
	b.draw(tail)
}

func truncate(s string, columns int) string {
	used := 0
	for i := 0; i < len(s); {
		cell, n := nextCell(s[i:])
		if used+n > columns {
			return s[:i]
		}
		used += n
		i += len(cell)
	}
	return s
}
