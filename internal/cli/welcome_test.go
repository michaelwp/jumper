package cli

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestFirstUseOnlyOnce(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "new")
	if !firstUse(dir) || firstUse(dir) {
		t.Fatal("the welcome must show exactly once")
	}
}

func TestWelcome(t *testing.T) {
	show := func(s screen, signedIn bool) (string, time.Duration) {
		var out bytes.Buffer
		var slept time.Duration
		welcome(&out, s, signedIn, true, func(d time.Duration) { slept += d })
		return out.String(), slept
	}
	animated, slept := show(screen{100, 40, true}, true)
	if !strings.Contains(animated, "\x1b[") || slept == 0 || slept > 1500*time.Millisecond {
		t.Errorf("animation took %s", slept)
	}
	if strings.Contains(animated, "Not signed in") {
		t.Error("asked a signed-in user to sign in")
	}
	for _, s := range []screen{{}, {100, 40, false}, {40, 40, false}} {
		out, slept := show(s, false)
		if strings.Contains(out, "\x1b") || slept != 0 || !strings.Contains(out, "Not signed in") {
			t.Errorf("%+v: %q", s, out)
		}
	}
	if out, slept := show(screen{100, 5, true}, true); slept != 0 || strings.Contains(out, "A\r") {
		t.Error("animated in a window that is too short")
	}
	var unasked bytes.Buffer
	welcome(&unasked, screen{}, true, false, nil)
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
			if n := len(frame(screen{}, i, i, left)); n != bannerRows {
				t.Fatalf("letter %d, %d left: %d rows", i, left, n)
			}
		}
	}
}
