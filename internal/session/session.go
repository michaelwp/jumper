// Package session saves conversations so they can be resumed.
package session

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"time"
)

// Session is one conversation. System, Tools and Messages are kept exactly as
// they were sent: the API ties each thinking block to everything before it, so
// rebuilding them differently would make the saved history invalid.
type Session struct {
	ID       string            `json:"id"`
	Dir      string            `json:"dir"`
	Model    string            `json:"model"`
	System   string            `json:"system"`
	Tools    json.RawMessage   `json:"tools"`
	Messages []json.RawMessage `json:"messages"`

	Used time.Time `json:"-"` // when it was last saved, set by Latest
}

var validID = regexp.MustCompile(`^[0-9]{8}-[0-9]{6}-[0-9a-f]{6}$`)

func New(dir, model, system string, tools json.RawMessage) *Session {
	var b [3]byte
	_, _ = rand.Read(b[:]) // never fails
	id := time.Now().Format("20060102-150405") + "-" + hex.EncodeToString(b[:])
	return &Session{ID: id, Dir: dir, Model: model, System: system, Tools: tools}
}

// ErrNone means that a directory has no saved session.
var ErrNone = errors.New("there is no saved session for this directory")

// Store is a directory of saved sessions.
type Store struct{ Dir string }

func (s Store) Save(sess *Session) error {
	data, err := json.Marshal(sess)
	if err != nil {
		return err
	}
	// Transcripts can hold file contents, so only the owner may read them.
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(s.Dir, ".tmp-*") // created with mode 0600
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), filepath.Join(s.Dir, sess.ID+".json"))
}

func (s Store) Load(id string) (*Session, error) {
	if !validID.MatchString(id) {
		return nil, fmt.Errorf("invalid session id %q", id)
	}
	data, err := os.ReadFile(filepath.Join(s.Dir, id+".json"))
	if err != nil {
		return nil, err
	}
	var sess Session
	if err := json.Unmarshal(data, &sess); err != nil {
		return nil, fmt.Errorf("session %s is damaged: %w", id, err)
	}
	return &sess, nil
}

// Latest returns the most recently used session for dir.
func (s Store) Latest(dir string) (*Session, error) {
	entries, err := os.ReadDir(s.Dir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	type file struct {
		id  string
		mod time.Time
	}
	var files []file
	for _, e := range entries {
		id, isJSON := cutJSON(e.Name())
		info, err := e.Info()
		if isJSON && err == nil && validID.MatchString(id) {
			files = append(files, file{id, info.ModTime()})
		}
	}
	sort.Slice(files, func(i, j int) bool { return files[i].mod.After(files[j].mod) })
	for _, f := range files {
		if sess, err := s.Load(f.id); err == nil && sess.Dir == dir {
			sess.Used = f.mod
			return sess, nil
		}
	}
	return nil, ErrNone
}

func cutJSON(name string) (string, bool) {
	ext := filepath.Ext(name)
	return name[:len(name)-len(ext)], ext == ".json"
}
