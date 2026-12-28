package session

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestRoundTrip(t *testing.T) {
	s := Store{Dir: filepath.Join(t.TempDir(), "x")}
	if _, err := s.Latest("/a"); err == nil {
		t.Fatal("found a session in an empty store")
	}
	msg := `{"role":"user","content":[{"type":"text","text":"a \u003c b"}]}`
	sess := New("/a", "m", "sys", json.RawMessage(`[]`))
	sess.Messages = []json.RawMessage{json.RawMessage(msg)}
	if err := s.Save(sess); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(New("/b", "m", "sys", json.RawMessage(`[]`))); err != nil {
		t.Fatal(err)
	}
	got, err := s.Latest("/a")
	if err != nil || got.ID != sess.ID || string(got.Messages[0]) != msg {
		t.Fatal(got, err)
	}
	info, _ := os.Stat(filepath.Join(s.Dir, sess.ID+".json"))
	if info.Mode().Perm() != 0o600 {
		t.Fatal(info.Mode())
	}
	if _, err := s.Load("../../etc/passwd"); err == nil {
		t.Fatal("accepted a path as an id")
	}
}
