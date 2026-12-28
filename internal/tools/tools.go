// Package tools implements the tools the model can call.
package tools

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// Tool is one capability offered to the model.
type Tool struct {
	Name        string
	Description string
	Properties  map[string]any
	Required    []string

	// Plan validates raw input and says what running it would do. It must have
	// no side effects, because it runs before the user has approved anything.
	Plan func(raw json.RawMessage) (*Call, error)
}

// Call is a validated tool call, ready to be approved and run.
type Call struct {
	Summary  string // one line, always shown
	Detail   string // shown when asking for approval
	ReadOnly bool   // safe to run in parallel with other read-only calls
	Ask      bool   // needs the user's approval
	// AlwaysKey identifies what "always allow" would cover. Empty means the
	// call must be approved individually every time.
	AlwaysKey string
	Run       func(ctx context.Context) (string, error)
}

// Env is the state the tools share during a session.
type Env struct {
	Root string // absolute, symlink-free working directory

	mu   sync.Mutex
	seen map[string][32]byte // content hash of each file when last read or written
}

func NewEnv(root string) (*Env, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	if abs, err = filepath.EvalSymlinks(abs); err != nil {
		return nil, err
	}
	return &Env{Root: abs, seen: map[string][32]byte{}}, nil
}

// All returns every tool, in a fixed order so the prompt cache stays valid.
func (e *Env) All() []Tool {
	return []Tool{e.readFile(), e.writeFile(), e.editFile(), e.glob(), e.grep(), e.bash()}
}

// resolve makes path absolute and follows symlinks, including for files that do
// not exist yet, then reports whether the result is inside the root.
func (e *Env) resolve(path string) (abs string, inside bool, err error) {
	if path == "" {
		path = "."
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(e.Root, path)
	}
	path = filepath.Clean(path)
	existing, rest := path, ""
	for {
		real, err := filepath.EvalSymlinks(existing)
		if err == nil {
			abs = filepath.Join(real, rest)
			break
		}
		if !errors.Is(err, os.ErrNotExist) {
			return "", false, err
		}
		// A dangling symlink would be followed on write, so refuse it.
		if _, lerr := os.Lstat(existing); lerr == nil {
			return "", false, fmt.Errorf("%s is a dangling symlink", existing)
		}
		rest = filepath.Join(filepath.Base(existing), rest)
		existing = filepath.Dir(existing)
	}
	rel, err := filepath.Rel(e.Root, abs)
	if err != nil {
		return "", false, err
	}
	inside = rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
	return abs, inside, nil
}

func (e *Env) display(abs string) string {
	if rel, err := filepath.Rel(e.Root, abs); err == nil && !strings.HasPrefix(rel, "..") {
		return rel
	}
	return abs
}

func (e *Env) remember(path string, content []byte) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.seen[path] = sha256.Sum256(content)
}

// checkFresh rejects changes to a file the model has not seen in its current state.
func (e *Env) checkFresh(path string, content []byte) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	hash, ok := e.seen[path]
	if !ok {
		return errors.New("read this file with read_file before changing it")
	}
	if hash != sha256.Sum256(content) {
		return errors.New("this file changed since you last read it; read it again first")
	}
	return nil
}

// decode parses tool input strictly. Input is streamed without server-side
// validation, so it can be malformed or incomplete.
func decode(raw json.RawMessage, required []string, dst any) error {
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(raw, &keys); err != nil {
		return fmt.Errorf("input is not a valid JSON object: %w", err)
	}
	for _, k := range required {
		if v, ok := keys[k]; !ok || string(v) == "null" {
			return fmt.Errorf("missing required parameter %q", k)
		}
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return fmt.Errorf("invalid input: %w", err)
	}
	return nil
}

func str(desc string) map[string]any {
	return map[string]any{"type": "string", "description": desc}
}

func integer(desc string) map[string]any {
	return map[string]any{"type": "integer", "description": desc}
}

func boolean(desc string) map[string]any {
	return map[string]any{"type": "boolean", "description": desc}
}

const maxOutput = 30_000

// capped keeps the beginning and end of what is written to it, so a runaway
// command cannot exhaust memory or the context window.
type capped struct {
	mu         sync.Mutex
	head, tail []byte
	dropped    int
}

func (c *capped) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := len(p)
	if room := maxOutput/2 - len(c.head); room > 0 {
		take := min(room, len(p))
		c.head = append(c.head, p[:take]...)
		p = p[take:]
	}
	c.tail = append(c.tail, p...)
	if extra := len(c.tail) - maxOutput/2; extra > 0 {
		c.dropped += extra
		c.tail = append(c.tail[:0], c.tail[extra:]...)
	}
	return n, nil
}

func (c *capped) String() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	s := string(c.head) + string(c.tail)
	if c.dropped > 0 {
		s = fmt.Sprintf("%s\n[... %d bytes omitted ...]\n%s", c.head, c.dropped, c.tail)
	}
	return strings.ToValidUTF8(s, "\uFFFD")
}

var _ io.Writer = (*capped)(nil)
