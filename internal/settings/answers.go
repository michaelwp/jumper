package settings

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
)

// Answers holds what the user has always allowed, for each project directory.
// An answer counts only in the project it was given for: the same command can
// do something else elsewhere.
type Answers map[string][]string

// LoadAnswers reads the answers from a file, which need not exist.
func LoadAnswers(path string) (Answers, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return Answers{}, nil
	}
	if err != nil {
		return nil, err
	}
	a := Answers{}
	if err := json.NewDecoder(bytes.NewReader(data)).Decode(&a); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if a == nil { // the file says null
		a = Answers{}
	}
	return a, nil
}

// Add records that key is always allowed in dir.
func (a Answers) Add(dir, key string) {
	if !slices.Contains(a[dir], key) {
		a[dir] = append(a[dir], key)
	}
}

// Remove takes back an answer.
func (a Answers) Remove(dir, key string) {
	a[dir] = slices.DeleteFunc(a[dir], func(k string) bool { return k == key })
	if len(a[dir]) == 0 {
		delete(a, dir)
	}
}

// Save writes the answers to a file that only the user can read or change.
func (a Answers) Save(path string) error { return writeJSON(path, a) }
