package cli

import (
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"
)

// fakeTerm is a small terminal emulator that knows what box uses.
type fakeTerm struct {
	t             *testing.T
	mu            sync.Mutex
	columns, rows int
	cells         [][]string // "" is the second half of a wide character
	x, y          int
	history       []string // rows that scrolled away
}

func newFakeTerm(t *testing.T, columns, rows int) *fakeTerm {
	f := &fakeTerm{t: t, columns: columns, rows: rows}
	for range rows {
		f.cells = append(f.cells, f.blank())
	}
	return f
}

func (f *fakeTerm) blank() []string {
	return strings.Split(strings.Repeat(" ", f.columns), "")
}

func (f *fakeTerm) size() (int, int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.columns, f.rows
}

// resize cuts or extends the screen, as simple terminals do.
func (f *fakeTerm) resize(columns, rows int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	old := f.cells
	f.columns, f.rows, f.cells = columns, rows, nil
	for i := range rows {
		row := f.blank()
		if i < len(old) {
			copy(row, old[i])
		}
		f.cells = append(f.cells, row)
	}
	f.x, f.y = min(f.x, columns-1), min(f.y, rows-1)
}

var sequence = regexp.MustCompile(`^\x1b\[(\??)(\d*)(?:;\d+)*([A-Za-z])`)

func (f *fakeTerm) Write(p []byte) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for s := string(p); s != ""; {
		if m := sequence.FindStringSubmatch(s); m != nil {
			s = s[len(m[0]):]
			if m[1] == "?" {
				continue
			}
			n, _ := strconv.Atoi(m[2])
			switch m[3] {
			case "A":
				if f.y < n {
					f.t.Errorf("moved %d rows up from row %d", n, f.y)
				}
				f.y = max(f.y-n, 0)
			case "G":
				f.x = n - 1
			case "H":
				f.x, f.y = 0, 0
			case "J":
				from := f.y
				if n == 2 {
					from = 0
				} else if f.x != 0 {
					f.t.Error("cleared from the middle of a row")
				}
				for i := from; i < f.rows; i++ {
					f.cells[i] = f.blank()
				}
			case "m":
			default:
				f.t.Errorf("unknown sequence %q", m[0])
			}
			continue
		}
		r, n := utf8.DecodeRuneInString(s)
		s = s[n:]
		switch r {
		case '\r':
			f.x = 0
		case '\n':
			if f.y++; f.y == f.rows {
				f.history = append(f.history, strings.Join(f.cells[0], ""))
				f.cells = append(f.cells[1:], f.blank())
				f.y--
			}
		default:
			w := runeWidth(r)
			if w == 0 {
				continue
			}
			if r < 0x20 || f.x+w > f.columns {
				f.t.Errorf("wrote %q at column %d of %d", r, f.x, f.columns)
				continue
			}
			f.cells[f.y][f.x] = string(r)
			if w == 2 {
				f.cells[f.y][f.x+1] = ""
			}
			f.x += w
		}
	}
	return len(p), nil
}

// text returns the screen without the empty rows at the end.
func (f *fakeTerm) text() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var rows []string
	for _, r := range f.cells {
		rows = append(rows, strings.TrimRight(strings.Join(r, ""), " "))
	}
	return strings.TrimRight(strings.Join(rows, "\n"), "\n")
}

// checkFrame fails unless everything on screen is inside a closed frame.
func (f *fakeTerm) checkFrame() {
	f.t.Helper()
	rows := strings.Split(f.text(), "\n")
	columns, _ := f.size()
	for i, r := range rows {
		first, _ := utf8.DecodeRuneInString(r)
		last, _ := utf8.DecodeLastRuneInString(r)
		pair := string(first) + string(last)
		want := "││ ├┤"
		if i == 0 {
			want += " ╭╮" // it may have scrolled away
		}
		if i == len(rows)-1 {
			want = "╰╯"
		}
		if pair == "" || !strings.Contains(want, pair) || textWidth(r) != columns {
			f.t.Errorf("row %d is not framed: %q\n%s", i, r, f.text())
			return
		}
	}
}
