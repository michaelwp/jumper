package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

func (e *Env) writeFile() Tool {
	req := []string{"path", "content"}
	return Tool{
		Name: "write_file",
		Description: "Create a file, or replace the whole content of one. Missing directories are created. " +
			"An existing file must have been read completely first. To change part of a file, use edit_file.",
		Properties: map[string]any{
			"path":    str("File path, absolute or relative to the working directory"),
			"content": str("The complete new content of the file"),
		},
		Required: req,
		Plan: func(raw json.RawMessage) (*Call, error) {
			var in struct {
				Path    string `json:"path"`
				Content string `json:"content"`
			}
			if err := decode(raw, req, &in); err != nil {
				return nil, err
			}
			path, inside, err := e.resolve(in.Path)
			if err != nil {
				return nil, err
			}
			summary := fmt.Sprintf("write %s (%d bytes)", e.display(path), len(in.Content))
			if info, err := os.Stat(path); err == nil {
				summary = fmt.Sprintf("replace all of %s (%d bytes, now %d)", e.display(path), len(in.Content), info.Size())
			}
			// check runs once now, so a bad write fails before the user is asked,
			// and again after approval, in case the file changed meanwhile.
			check := func() (os.FileMode, error) {
				old, info, err := readRegular(path)
				if errors.Is(err, os.ErrNotExist) {
					return 0o644, nil
				}
				if err != nil {
					return 0, err
				}
				return info.Mode().Perm(), e.checkWhole(path, old)
			}
			if inside {
				if _, err := check(); err != nil {
					return nil, err
				}
			}
			return &Call{
				Summary:   summary,
				Kind:      Change,
				Detail:    outsideNote(inside) + prefixLines("+ ", in.Content),
				Ask:       true,
				AlwaysKey: e.changeKey(path, inside),
				Run: func(context.Context) (string, error) {
					mode, err := check()
					if err != nil {
						return "", err
					}
					if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
						return "", err
					}
					if err := os.WriteFile(path, []byte(in.Content), mode); err != nil {
						return "", err
					}
					e.rememberWhole(path, []byte(in.Content))
					return "Wrote " + e.display(path), nil
				},
			}, nil
		},
	}
}
