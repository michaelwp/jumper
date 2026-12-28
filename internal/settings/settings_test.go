package settings

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDefaultsAreValid(t *testing.T) {
	s := Settings{}.WithDefaults()
	if s != defaults || s.Check() != nil {
		t.Errorf("%+v", s)
	}
	for _, name := range Names {
		if s.Get(name) == "" {
			t.Errorf("%s has no default", name)
		}
	}
}

func TestSet(t *testing.T) {
	var s Settings
	for _, c := range [][2]string{{"confirm", "edits"}, {"model", "claude-x"}, {"effort", "max"}, {"max-steps", "7"}, {"max-tokens", "9"}} {
		if err := s.Set(c[0], c[1]); err != nil || s.Get(c[0]) != c[1] {
			t.Errorf("%s: %q %v", c[0], s.Get(c[0]), err)
		}
	}
	before := s
	for _, c := range [][2]string{{"confirm", "yes"}, {"confirm", ""}, {"model", ""}, {"model", "a b"}, {"effort", "MAX"}, {"max-steps", "0"}, {"max-tokens", "1e3"}, {"colour", "red"}} {
		if s.Set(c[0], c[1]) == nil {
			t.Errorf("accepted %q", c)
		}
	}
	if s != before {
		t.Errorf("an invalid value changed something: %+v", s)
	}
	if err := s.Set("model", "default"); err != nil || s.Model != "" || s.WithDefaults().Model != defaults.Model {
		t.Errorf("not back to the default: %+v %v", s, err)
	}
}

func TestSaveAndLoad(t *testing.T) {
	path := filepath.Join(t.TempDir(), "new", "settings.json")
	if s, err := Load(path); err != nil || s != (Settings{}) {
		t.Fatalf("%+v %v", s, err)
	}
	want := Settings{Confirm: ConfirmEdits, MaxSteps: 5}
	if err := want.Save(path); err != nil {
		t.Fatal(err)
	}
	if got, err := Load(path); err != nil || got != want {
		t.Errorf("%+v %v", got, err)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("%v %v", info, err)
	}
	if b, _ := os.ReadFile(path); strings.Contains(string(b), "model") {
		t.Errorf("saved a default: %s", b)
	}
}

func TestLoadRejectsMistakes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	for _, bad := range []string{`{`, `{"confrim":"ask"}`, `{"confirm":"nope"}`, `{"max-steps":-1}`} {
		if err := os.WriteFile(path, []byte(bad), 0o600); err != nil {
			t.Fatal(err)
		}
		if s, err := Load(path); err == nil || !strings.Contains(err.Error(), path) || s != (Settings{}) {
			t.Errorf("%s: %+v %v", bad, s, err)
		}
	}
}
