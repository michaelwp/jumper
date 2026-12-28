package tools

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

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
