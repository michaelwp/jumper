package tools

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestPathsOutsideRootNeedApproval(t *testing.T) {
	e, _ := setup(t)
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(e.Root, "link")); err != nil {
		t.Fatal(err)
	}
	put(t, e, "in", "x")
	for path, ask := range map[string]bool{"in": false, "missing/x": false, "..": true, "link/x": true, "/etc/hosts": true} {
		raw, _ := json.Marshal(m{"path": path})
		c, err := e.readFile().Plan(raw)
		if err != nil {
			t.Fatal(path, err)
		}
		if c.Ask != ask {
			t.Errorf("%s: Ask = %v", path, c.Ask)
		}
	}
	raw, _ := json.Marshal(m{"path": "link/new", "content": "x"})
	c, err := e.writeFile().Plan(raw)
	if err != nil || c.AlwaysKey != "" {
		t.Fatalf("a write through a symlink must be approved each time: %v %v", c, err)
	}
	if err := os.Symlink(filepath.Join(outside, "gone"), filepath.Join(e.Root, "dangling")); err != nil {
		t.Fatal(err)
	}
	raw, _ = json.Marshal(m{"path": "dangling", "content": "x"})
	_, err = e.writeFile().Plan(raw)
	wantErr(t, err, "dangling")
}

func TestSomeFilesNeedApprovalEachTime(t *testing.T) {
	e, _ := setup(t)
	if err := e.Protect(filepath.Join(e.Root, ".jumper")); err != nil {
		t.Fatal(err)
	}
	for path, free := range map[string]bool{
		"a.go": true, ".github/x.yml": true, "sub/new/a.go": true, ".gitignore": true,
		".git/hooks/pre-commit": false, "sub/.git/config": false, ".GIT/config": false,
		".jumper/settings.json": false, ".jumper/new/x": false,
	} {
		raw, _ := json.Marshal(m{"path": path, "content": "x"})
		c, err := e.writeFile().Plan(raw)
		if err != nil {
			t.Fatal(err)
		}
		if !c.Ask || (c.AlwaysKey == EditsKey) != free {
			t.Errorf("%s: key %q", path, c.AlwaysKey)
		}
	}
}
