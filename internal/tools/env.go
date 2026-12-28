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

	protected os.FileInfo // see Protect

	mu   sync.Mutex
	seen map[string]*seenFile
}

// seenFile is what the model knows of a file.
type seenFile struct {
	hash   [32]byte // of the content when last read or written
	lines  []bool   // the lines that were read, nil if that is not known
	unread int      // how many were not; 0 means the model knows the whole file
}

func NewEnv(root string) (*Env, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	if abs, err = filepath.EvalSymlinks(abs); err != nil {
		return nil, err
	}
	return &Env{Root: abs, seen: map[string]*seenFile{}}, nil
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

// rememberWhole records content that the model knows completely.
func (e *Env) rememberWhole(path string, content []byte) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.seen[path] = &seenFile{hash: sha256.Sum256(content)}
}

// rememberLines records that the model read the lines from start up to end,
// counted from 0, of a file with total lines. Parts add up in any order, because
// reads run together.
func (e *Env) rememberLines(path string, content []byte, start, end, total int) {
	hash := sha256.Sum256(content)
	e.mu.Lock()
	defer e.mu.Unlock()
	s := e.seen[path]
	if s == nil || s.hash != hash || s.lines == nil && s.unread > 0 {
		s = &seenFile{hash: hash, lines: make([]bool, total), unread: total}
		e.seen[path] = s
	}
	for i := start; i < end && s.unread > 0; i++ {
		if !s.lines[i] {
			s.lines[i] = true
			s.unread--
		}
	}
	if s.unread == 0 {
		s.lines = nil
	}
}

// rememberEdit records an edit. It does not show the model the rest of the
// file, and moves lines, so a file that was read in part has to be read again
// before it can be replaced.
func (e *Env) rememberEdit(path string, content []byte) {
	e.mu.Lock()
	defer e.mu.Unlock()
	s := &seenFile{hash: sha256.Sum256(content)}
	if old := e.seen[path]; old == nil || old.unread > 0 {
		s.unread = 1
	}
	e.seen[path] = s
}

// checkFresh rejects changes to a file the model has not seen in its current state.
func (e *Env) checkFresh(path string, content []byte) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	s := e.seen[path]
	if s == nil {
		return errors.New("read this file with read_file before changing it")
	}
	if s.hash != sha256.Sum256(content) {
		return errors.New("this file changed since you last read it; read it again first")
	}
	return nil
}

// checkWhole is checkFresh for replacing a file, which would also lose the
// lines the model has not read.
func (e *Env) checkWhole(path string, content []byte) error {
	if err := e.checkFresh(path, content); err != nil {
		return err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.seen[path].unread > 0 {
		return errors.New("you have read only part of this file; read all of it before replacing it, or use edit_file")
	}
	return nil
}

// Protect makes every change below dir need its own approval. The directory is
// created if needed.
func (e *Env) Protect(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	info, err := os.Stat(dir)
	e.protected = info
	return err
}

// isProtected compares directories and not their names, which can be spelled
// in more than one way.
func (e *Env) isProtected(path string) bool {
	for e.protected != nil {
		if info, err := os.Stat(path); err == nil && os.SameFile(info, e.protected) {
			return true
		}
		parent := filepath.Dir(path)
		if parent == path {
			return false
		}
		path = parent
	}
	return false
}
