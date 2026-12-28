package settings

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestAnswers(t *testing.T) {
	path := filepath.Join(t.TempDir(), "new", "allowed.json")
	a, err := LoadAnswers(path)
	if err != nil || len(a) != 0 {
		t.Fatalf("%v %v", a, err)
	}
	for _, key := range []string{"one", "two\nlines <&>", "one"} {
		a.Add("/p", key)
	}
	a.Add("/q", "three")
	if err := a.Save(path); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("%v %v", info, err)
	}
	b, err := LoadAnswers(path)
	if err != nil || !slices.Equal(b["/p"], []string{"one", "two\nlines <&>"}) || !slices.Equal(b["/q"], []string{"three"}) {
		t.Errorf("%q %v", b, err)
	}
	b.Remove("/p", "one")
	b.Remove("/q", "three")
	b.Remove("/r", "nothing")
	if len(b) != 1 || !slices.Equal(b["/p"], []string{"two\nlines <&>"}) {
		t.Errorf("%q", b)
	}
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadAnswers(path); err == nil {
		t.Error("accepted a broken file")
	}
}
