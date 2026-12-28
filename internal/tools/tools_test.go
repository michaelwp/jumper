package tools

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func setup(t *testing.T) (*Env, func(name string, in any) (string, error)) {
	t.Helper()
	e, err := NewEnv(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return e, func(name string, in any) (string, error) {
		raw, _ := json.Marshal(in)
		for _, tool := range e.All() {
			if tool.Name == name {
				c, err := tool.Plan(raw)
				if err != nil {
					return "", err
				}
				return c.Run(context.Background())
			}
		}
		t.Fatalf("no tool %s", name)
		return "", nil
	}
}

type m = map[string]any

func put(t *testing.T, e *Env, name, content string) string {
	t.Helper()
	p := filepath.Join(e.Root, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func wantErr(t *testing.T, err error, part string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), part) {
		t.Fatalf("got error %v, want one containing %q", err, part)
	}
}

func TestInputIsValidated(t *testing.T) {
	e, _ := setup(t)
	for _, tool := range e.All() {
		for _, bad := range []string{`{}`, `null`, `[`, `{"nope":1}`, ``} {
			if _, err := tool.Plan(json.RawMessage(bad)); err == nil {
				t.Errorf("%s accepted %q", tool.Name, bad)
			}
		}
		for _, r := range tool.Required {
			if tool.Properties[r] == nil {
				t.Errorf("%s requires undeclared %s", tool.Name, r)
			}
		}
	}
}
