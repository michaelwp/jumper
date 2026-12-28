package cli

import (
	"strings"
	"testing"
)

func TestFleaLandsOnEachLetter(t *testing.T) {
	for i := range letters {
		lines := banner(screen{}, i+1, i, 0)
		legs, letter := []rune(lines[airRows-1]), []rune(lines[airRows])
		if !strings.HasSuffix(strings.TrimRight(string(legs), " "), strings.TrimSpace(fleaSitting[1])) {
			t.Fatalf("letter %d: the flea is not standing on it: %q", i, string(legs))
		}
		// The letter is the last one shown, and the flea stands over it.
		start := len([]rune(strings.TrimRight(string(legs), " "))) - len([]rune(strings.TrimSpace(fleaSitting[1])))
		if start >= len(letter)+2 {
			t.Errorf("letter %d ends at %d but the flea starts at %d", i, len(letter), start)
		}
	}
}

func TestFleaIsWholeInEveryFrame(t *testing.T) {
	for i := range letters {
		last := -1
		for left := hopFrames - 1; left >= 0; left-- {
			flea := fleaJumping
			if left == 0 {
				flea = fleaSitting
			}
			air := banner(screen{}, i, i, left)[:airRows]
			row := -1
			for r, line := range air {
				if strings.Contains(line, flea[0]) {
					row = r
				}
			}
			if row < 0 || row+1 >= airRows || !strings.Contains(air[row+1], strings.TrimSpace(flea[1])) {
				t.Fatalf("letter %d, %d to go: the flea is cut off:\n%s", i, left, strings.Join(air, "\n"))
			}
			x := strings.Index(air[row], flea[0])
			if x < last {
				t.Errorf("letter %d, %d to go: the flea moved back", i, left)
			}
			last = x
		}
	}
}

func TestSmallFleaHopsAndTurns(t *testing.T) {
	for i, h := range hops {
		next := hops[(i+1)%len(hops)]
		if inAir, nextInAir := strings.Contains(h, "▀"), strings.Contains(next, "▀"); inAir == nextInAir {
			t.Errorf("frames %d and %d are both in the air or both on the ground", i, i+1)
		}
		facesLeft := strings.Contains(h, ".▟") || strings.Contains(h, "'▜")
		if facesLeft != (i >= len(hops)/2) {
			t.Errorf("frame %d faces the wrong way: %q", i, h)
		}
	}
}
