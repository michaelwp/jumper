package cli

import (
	"fmt"
	"io"
	"strings"
	"time"

	"jumper/internal/settings"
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

// confirmText explains the values of the confirm setting.
var confirmText = map[string]string{
	settings.ConfirmAsk:   "I ask before I change files or run commands.",
	settings.ConfirmEdits: "I change files in this folder without asking, but ask before I run commands.",
	settings.ConfirmNever: "Confirmation is off: I change files and run commands without asking.",
}

// confirmLine is confirmText, in a color that warns when nothing is asked.
func confirmLine(s screen, confirm string) string {
	if confirm == settings.ConfirmNever {
		return s.paint(colorWarning, confirmText[confirm])
	}
	return confirmText[confirm]
}

// welcome writes the welcome screen to w. If play is set and there is room, it
// first gets the pictures of an animation, one by one, and nil at the end.
func welcome(w io.Writer, s screen, signedIn bool, confirm string, play func(lines []string)) {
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
	fmt.Fprintln(w, "  "+s.paint(colorHeading, "Try one of these:"))
	for _, p := range []string{"explain how this project fits together", "find a bug, and show me before you fix it", "write tests for the code I changed last"} {
		fmt.Fprintf(w, "    %s %s\n", s.paint(colorUser, ">"), p)
	}
	fmt.Fprintln(w, "\n  "+s.paint(colorHeading, "Look before you leap:"))
	fmt.Fprintln(w, "    "+confirmLine(s, confirm))
	fmt.Fprintln(w, "    What I read in this folder is sent to the Claude API.")
	fmt.Fprintln(w, "\n  "+s.paint(colorHeading, "Handy to know:"))
	tip("/help", "list the commands")
	tip("/set", "change and save settings, such as when I ask")
	tip("/welcome", "show this again")
	tip("Ctrl-C", "stop what I am doing")
	if !signedIn {
		fmt.Fprintln(w, "\n  "+s.paint(colorWarning, "Not signed in yet? Quit, then run `ant auth login` or set ANTHROPIC_API_KEY."))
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
			line = strings.Repeat(" ", x) + s.paint(colorFlea, strings.TrimRight(flea[part], " "))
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
