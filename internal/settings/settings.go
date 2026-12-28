// Package settings keeps the user's preferences between runs.
package settings

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// Values of Confirm.
const (
	ConfirmAsk   = "ask"   // ask before every change and command
	ConfirmEdits = "edits" // change files in the working directory without asking
	ConfirmNever = "never" // never ask
)

// Settings holds what the user has set. Empty fields were not set, so that a
// new version of the program can still change their defaults.
type Settings struct {
	Confirm   string `json:"confirm,omitempty"`
	Model     string `json:"model,omitempty"`
	Effort    string `json:"effort,omitempty"`
	MaxSteps  int    `json:"max-steps,omitempty"`
	MaxTokens int64  `json:"max-tokens,omitempty"`
}

var defaults = Settings{Confirm: ConfirmAsk, Model: "claude-opus-5-6", Effort: "medium", MaxSteps: 100, MaxTokens: 128000}

// Names lists the settings in the order to show them.
var Names = []string{"confirm", "model", "effort", "max-steps", "max-tokens"}

var choices = map[string][]string{
	"confirm": {ConfirmAsk, ConfirmEdits, ConfirmNever},
	"effort":  {"low", "medium", "high", "xhigh", "max"},
}

// WithDefaults fills in what was not set.
func (s Settings) WithDefaults() Settings {
	for _, name := range Names {
		if s.Get(name) == "" {
			// The defaults are valid.
			_ = s.Set(name, defaults.Get(name))
		}
	}
	return s
}

// Get returns a setting as text, or nothing if it is not set.
func (s Settings) Get(name string) string {
	number := func(n int64) string {
		if n == 0 {
			return ""
		}
		return strconv.FormatInt(n, 10)
	}
	switch name {
	case "confirm":
		return s.Confirm
	case "model":
		return s.Model
	case "effort":
		return s.Effort
	case "max-steps":
		return number(int64(s.MaxSteps))
	case "max-tokens":
		return number(s.MaxTokens)
	}
	return ""
}

// Set changes one setting. The value "default" forgets it.
func (s *Settings) Set(name, value string) error {
	if !slices.Contains(Names, name) {
		return fmt.Errorf("there is no setting %q; the settings are %s", name, strings.Join(Names, ", "))
	}
	if value == "default" {
		value = ""
	} else if err := check(name, value); err != nil {
		return err
	}
	switch name {
	case "confirm":
		s.Confirm = value
	case "model":
		s.Model = value
	case "effort":
		s.Effort = value
	case "max-steps":
		s.MaxSteps, _ = strconv.Atoi(value) // checked above
	case "max-tokens":
		s.MaxTokens, _ = strconv.ParseInt(value, 10, 64)
	}
	return nil
}

func check(name, value string) error {
	if list := choices[name]; list != nil {
		if !slices.Contains(list, value) {
			return fmt.Errorf("%s must be one of %s, not %q", name, strings.Join(list, ", "), value)
		}
		return nil
	}
	if name == "model" {
		if value == "" || strings.ContainsAny(value, " \t\n") {
			return fmt.Errorf("%q is not a model id", value)
		}
		return nil
	}
	if n, err := strconv.ParseInt(value, 10, 32); err != nil || n < 1 {
		return fmt.Errorf("%s must be a whole number above 0, not %q", name, value)
	}
	return nil
}

// Check reports the first invalid setting. Settings that are not set are fine.
func (s Settings) Check() error {
	for _, name := range Names {
		if v := s.Get(name); v != "" {
			if err := check(name, v); err != nil {
				return err
			}
		}
	}
	return nil
}

// Load reads the settings from a file, which need not exist.
func Load(path string) (Settings, error) {
	var s Settings
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields() // a misspelled name should not go unnoticed
	if err := dec.Decode(&s); err != nil {
		return Settings{}, fmt.Errorf("%s: %w", path, err)
	}
	if err := s.Check(); err != nil {
		return Settings{}, fmt.Errorf("%s: %w", path, err)
	}
	return s, nil
}

// Save writes the settings to a file that only the user can read or change.
func (s Settings) Save(path string) error { return writeJSON(path, s) }

func writeJSON(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*") // created with mode 0600
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(append(data, '\n')); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
