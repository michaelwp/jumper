package term

import (
	"strings"
	"testing"
)

func TestCleanHidesEscapes(t *testing.T) {
	if got := Clean("a\x1b[2K\rb\u202e\n"); strings.ContainsAny(got, "\x1b\r\u202e") || !strings.HasSuffix(got, "\n") {
		t.Fatalf("%q", got)
	}
}
