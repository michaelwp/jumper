package cli

import (
	"fmt"
	"io"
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

// The flea faces right. In the air its legs trail behind.
var (
	fleaSitting = []string{"▟██▙•", "╱╲╱╲ "}
	fleaJumping = []string{"▟██▙•", "╱╱╱  "}
)

const (
	airRows    = 4 // room above the letters for the hop
	hopFrames  = 5
	frameTime  = 35 * time.Millisecond
	bannerRows = airRows + 5
	minColumns = 48             // the banner fits
	minRows    = bannerRows + 5 // with the frame and the input
)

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

// welcome writes the welcome screen to w. If play is set and there is room, it
// first gets the pictures of an animation, one by one, and nil at the end.
func welcome(w io.Writer, s screen, signedIn, asks bool, play func(lines []string)) {
	fmt.Fprintln(w)
	if s.columns < minColumns {
		fmt.Fprintln(w, "  "+s.paint("1", "jumper"))
	} else {
		if play != nil && s.rows >= minRows {
			animate(s, play)
		}
		fmt.Fprintln(w, strings.Join(banner(s, len(letters), len(letters)-1, 0), "\n"))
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

// animate hops along the name; each letter appears where the flea lands.
func animate(s screen, play func(lines []string)) {
	for i := range letters {
		for left := hopFrames - 1; left >= 0; left-- {
			shown := i
			if left == 0 {
				shown++
			}
			play(banner(s, shown, i, left))
		}
	}
	play(nil)
}

// banner draws the banner with some letters shown and the flea on its way to
// a letter, with left frames to go before it lands.
func banner(s screen, shown, target, left int) []string {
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
	x := max(to-(to-from)*left/hopFrames-2, 0) // the flea's left edge
	flea := fleaSitting
	if left > 0 {
		flea = fleaJumping
	}
	height := [hopFrames]int{0, 1, 2, 2, 1}[left]

	lines := make([]string, 0, bannerRows)
	for row := range airRows {
		line := ""
		if part := row - (airRows - len(flea) - height); part >= 0 && part < len(flea) {
			line = strings.Repeat(" ", x) + s.paint("33", strings.TrimRight(flea[part], " "))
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
