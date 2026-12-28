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

func TestDamagedSession(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	good := New("/a", "m", "sys", json.RawMessage(`[]`))
	if err := s.Save(good); err != nil {
		t.Fatal(err)
	}
	const id = "20990101-000000-abcdef"
	if err := os.WriteFile(filepath.Join(s.Dir, id+".json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Load(id); err == nil {
		t.Error("loaded a damaged session")
	}
	if got, err := s.Latest("/a"); err != nil || got.ID != good.ID {
		t.Errorf("a damaged session hid a good one: %v %v", got, err)
	}
}
