package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
)

func (e *Env) editFile() Tool {
	req := []string{"path", "old_text", "new_text"}
	return Tool{
		Name: "edit_file",
		Description: "Replace exact text in a file that you have read. old_text must match the file exactly, " +
			"including whitespace and without line numbers, and must occur once unless replace_all is true.",
		Properties: map[string]any{
			"path":        str("File path, absolute or relative to the working directory"),
			"old_text":    str("Exact text to replace"),
			"new_text":    str("Text to put in its place"),
			"replace_all": boolean("Replace every occurrence. Default false"),
		},
		Required: req,
		Plan: func(raw json.RawMessage) (*Call, error) {
			var in struct {
				Path       string `json:"path"`
				OldText    string `json:"old_text"`
				NewText    string `json:"new_text"`
				ReplaceAll bool   `json:"replace_all"`
			}
			if err := decode(raw, req, &in); err != nil {
				return nil, err
			}
			if in.OldText == "" {
				return nil, errors.New("old_text must not be empty")
			}
			if in.OldText == in.NewText {
				return nil, errors.New("old_text and new_text are the same")
			}
			path, inside, err := e.resolve(in.Path)
			if err != nil {
				return nil, err
			}
			summary := "edit " + e.display(path)
			if in.ReplaceAll {
				summary += " (every occurrence)"
			}
			// apply runs once now, so a bad edit fails before the user is asked,
			// and again after approval, in case the file changed meanwhile.
			apply := func() (string, os.FileMode, error) {
				old, info, err := readRegular(path)
				if err != nil {
					return "", 0, err
				}
				if err := e.checkFresh(path, old); err != nil {
					return "", 0, err
				}
				n := strings.Count(string(old), in.OldText)
				if n == 0 {
					return "", 0, errors.New("old_text was not found in the file")
				}
				if n > 1 && !in.ReplaceAll {
					return "", 0, fmt.Errorf("old_text occurs %d times; add surrounding text to make it unique or set replace_all", n)
				}
				return strings.ReplaceAll(string(old), in.OldText, in.NewText), info.Mode().Perm(), nil
			}
			if inside {
				if _, _, err := apply(); err != nil {
					return nil, err
				}
			}
			return &Call{
				Summary:   summary,
				Kind:      Change,
				Detail:    outsideNote(inside) + diff(in.OldText, in.NewText),
				Ask:       true,
				AlwaysKey: e.changeKey(path, inside),
				Run: func(context.Context) (string, error) {
					updated, mode, err := apply()
					if err != nil {
						return "", err
					}
					if err := os.WriteFile(path, []byte(updated), mode); err != nil {
						return "", err
					}
					e.rememberEdit(path, []byte(updated))
					return "Edited " + e.display(path), nil
				},
			}, nil
		},
	}
}
