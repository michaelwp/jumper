package term

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFileIsNotATerminal(t *testing.T) {
	f, err := os.Create(filepath.Join(t.TempDir(), "f"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if IsTerminal(f) || Color(f) {
		t.Error("a file was taken for a terminal")
	}
	if c, r := Size(f); c != 0 || r != 0 {
		t.Errorf("size %dx%d", c, r)
	}
}
