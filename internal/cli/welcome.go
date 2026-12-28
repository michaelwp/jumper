package cli

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// letters spell the name in the banner. Rows of one letter are equally wide.
var letters = [][]string{
	{"   ██", "   ██", "   ██", "██ ██", " ███ "},
	{"██ ██", "██ ██", "██ ██", "██ ██", " ███ "},
	{"██   ██", "███ ███", "███████", "██ █ ██", "██   ██"},
	{"████ ", "██ ██", "████ ", "██   ", "██   "},
	{"█████", "██   ", "████ ", "██   ", "█████"},
	{"████ ", "██ ██", "████ ", "██ ██", "██ ██"},
}

const (
	airRows    = 3 // room above the letters for the hop
	hopFrames  = 5
	frameTime  = 35 * time.Millisecond
	bannerRows = airRows + 5
	minColumns = 48 // the banner fits
	minRows    = bannerRows + 2
)

// firstUse reports whether the welcome has not been shown yet, and records
// that it now has. If that cannot be recorded, it is not shown at all, rather
// than on every start.
func firstUse(dir string) bool {
	marker := filepath.Join(dir, "welcomed")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return false
	}
	f, err := os.OpenFile(marker, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return false
	}
	return f.Close() == nil
}

// screen says what the terminal can show.
type screen struct {
	columns, rows int // 0 when the output is not a terminal
	color         bool
}

func (s screen) paint(code, text string) string {
	if !s.color || text == "" {
		return text
	}
	return "\x1b[" + code + "m" + text + "\x1b[0m"
}

func welcome(w io.Writer, s screen, signedIn, asks bool, sleep func(time.Duration)) {
	fmt.Fprintln(w)
	switch {
	case s.columns < minColumns:
		fmt.Fprintln(w, "  "+s.paint("1", "jumper"))
	case !s.color || s.rows < minRows:
		fmt.Fprint(w, strings.Join(frame(s, len(letters), len(letters)-1, 0), "\n")+"\n")
	default:
		animate(w, s, sleep)
	}

	tip := func(name, text string) {
		fmt.Fprintf(w, "    %s  %s\n", s.paint("36", fmt.Sprintf("%-8s", name)), text)
	}
	fmt.Fprintf(w, "\n  %s\n\n", s.paint("1", "Welcome! Tell me what to build, fix or explain."))
	fmt.Fprintln(w, "  Try one of these:")
	for _, p := range []string{"explain how this project fits together", "find a bug, and show me before you fix it", "write tests for the code I changed last"} {
		fmt.Fprintf(w, "    %s %s\n", s.paint("33", ">"), p)
	}
	fmt.Fprintln(w, "\n  Look before you leap:")
	if asks {
		fmt.Fprintln(w, "    I ask before I change files or run commands.")
	} else {
		fmt.Fprintln(w, "    You started me with -yes, so I change files and run commands without asking.")
	}
	fmt.Fprintln(w, "    What I read in this folder is sent to the Claude API.")
	fmt.Fprintln(w, "\n  Handy to know:")
	tip("/help", "list the commands")
	tip("/welcome", "show this again")
	tip("Ctrl-C", "stop what I am doing")
	if !signedIn {
		fmt.Fprintln(w, "\n  Not signed in yet? Quit, then run `ant auth login` or set ANTHROPIC_API_KEY.")
	}
	fmt.Fprintln(w)
}

// animate hops along the name; each letter appears where the jumper lands.
func animate(w io.Writer, s screen, sleep func(time.Duration)) {
	first := true
	for i := range letters {
		for step := 1; step <= hopFrames; step++ {
			shown := i
			if step == hopFrames {
				shown++
			}
			if !first {
				fmt.Fprintf(w, "\x1b[%dA", bannerRows)
			}
			first = false
			for _, line := range frame(s, shown, i, hopFrames-step) {
				fmt.Fprintf(w, "\r\x1b[K%s\n", line)
			}
			sleep(frameTime)
		}
	}
}

// frame draws the banner with some letters shown and the jumper on its way to
// a letter, with left frames to go before it lands.
func frame(s screen, shown, target, left int) []string {
	center := func(i int) int { // column of the middle of a letter
		x := 2
		for _, l := range letters[:max(i, 0)] {
			x += len([]rune(l[0])) + 2
		}
		if i < 0 {
			return 0
		}
		return x + len([]rune(letters[i][0]))/2
	}
	from, to := center(target-1), center(target)
	x := to - (to-from)*left/hopFrames
	height := [hopFrames]int{0, 1, 2, 2, 1}[left]

	lines := make([]string, 0, bannerRows)
	for row := range airRows {
		line := ""
		if row == airRows-1-height {
			figure := "o"
			if left > 0 {
				figure = "°"
			}
			line = strings.Repeat(" ", x) + s.paint("1;33", figure)
		}
		lines = append(lines, line)
	}
	for row := range letters[0] {
		var b strings.Builder
		for _, l := range letters[:shown] {
			b.WriteString("  " + l[row])
		}
		lines = append(lines, s.paint("36", strings.TrimRight(b.String(), " ")))
	}
	return lines
}
