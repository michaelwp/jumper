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
			"An existing file must have been read first. To change part of a file, use edit_file.",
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
			return &Call{
				Summary:   fmt.Sprintf("write %s (%d bytes)", e.display(path), len(in.Content)),
				Kind:      Change,
				Detail:    outsideNote(inside) + prefixLines("+ ", in.Content),
				Ask:       true,
				AlwaysKey: e.changeKey(path, inside),
				Run: func(context.Context) (string, error) {
					mode := os.FileMode(0o644)
					old, info, err := readRegular(path)
					switch {
					case err == nil:
						if err := e.checkFresh(path, old); err != nil {
							return "", err
						}
						mode = info.Mode().Perm()
					case !errors.Is(err, os.ErrNotExist):
						return "", err
					}
					if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
						return "", err
					}
					if err := os.WriteFile(path, []byte(in.Content), mode); err != nil {
						return "", err
					}
					e.remember(path, []byte(in.Content))
					return "Wrote " + e.display(path), nil
				},
			}, nil
		},
	}
}
