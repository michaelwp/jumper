package cli

import (
	"bytes"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestWelcome(t *testing.T) {
	show := func(s screen, signedIn bool) (out string, pictures int) {
		var w bytes.Buffer
		last := []string{"unset"}
		welcome(&w, s, signedIn, "ask", func(lines []string) { last = lines; pictures++ })
		if pictures > 0 && last != nil {
			t.Error("the animation was not ended")
		}
		return w.String(), pictures
	}
	out, pictures := show(screen{100, 40, true}, true)
	if pictures != len(letters)*hopFrames+1 || !strings.Contains(out, "\x1b[") {
		t.Errorf("%d pictures", pictures)
	}
	if strings.Contains(out, "Not signed in") {
		t.Error("asked a signed-in user to sign in")
	}
	for _, s := range []screen{{}, {100, 10, false}, {40, 40, false}} {
		out, pictures := show(s, false)
		if strings.Contains(out, "\x1b") || pictures != 0 || !strings.Contains(out, "Not signed in") {
			t.Errorf("%+v: %d pictures, %q", s, pictures, out)
		}
	}
	var unasked bytes.Buffer
	welcome(&unasked, screen{}, true, "never", nil)
	if strings.Contains(unasked.String(), "I ask before") {
		t.Error("claims to ask when it does not")
	}
	plain, _ := show(screen{100, 40, false}, false)
	for _, line := range strings.Split(plain, "\n") {
		if n := utf8.RuneCountInString(line); n > 80 {
			t.Errorf("%d columns: %s", n, line)
		}
	}
}

func TestFramesKeepTheirHeight(t *testing.T) {
	for i := range letters {
		for left := range hopFrames {
			if n := len(banner(screen{}, i, i, left)); n != bannerRows {
				t.Fatalf("letter %d, %d left: %d rows", i, left, n)
			}
		}
	}
}
