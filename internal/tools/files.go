package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	maxFileBytes = 10 << 20
	defaultLines = 2000
	maxReadBytes = 100_000
)

func readRegular(path string) ([]byte, os.FileInfo, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, nil, fmt.Errorf("%s is not a regular file", path)
	}
	if info.Size() > maxFileBytes {
		return nil, nil, fmt.Errorf("%s is %d bytes; the limit is %d", path, info.Size(), maxFileBytes)
	}
	b, err := os.ReadFile(path)
	return b, info, err
}

func (e *Env) readFile() Tool {
	req := []string{"path"}
	return Tool{
		Name: "read_file",
		Description: "Read a text file. Each line is returned with its 1-based line number and a tab in front, " +
			"which are not part of the file. Long files are returned in parts: use offset and limit to read on.",
		Properties: map[string]any{
			"path":   str("File path, absolute or relative to the working directory"),
			"offset": integer("First line to return, counted from 1. Default 1"),
			"limit":  integer("Maximum number of lines to return. Default 2000"),
		},
		Required: req,
		Plan: func(raw json.RawMessage) (*Call, error) {
			var in struct {
				Path   string `json:"path"`
				Offset int    `json:"offset"`
				Limit  int    `json:"limit"`
			}
			if err := decode(raw, req, &in); err != nil {
				return nil, err
			}
			if in.Offset < 0 || in.Limit < 0 {
				return nil, errors.New("offset and limit must be positive")
			}
			path, inside, err := e.resolve(in.Path)
			if err != nil {
				return nil, err
			}
			return &Call{
				Summary: "read " + e.display(path), Detail: outsideNote(inside),
				ReadOnly: true, Ask: !inside,
				Run: func(context.Context) (string, error) {
					return e.read(path, max(in.Offset, 1), in.Limit)
				},
			}, nil
		},
	}
}

func (e *Env) read(path string, offset, limit int) (string, error) {
	content, _, err := readRegular(path)
	if err != nil {
		return "", err
	}
	if bytes.IndexByte(content, 0) >= 0 {
		return "", errors.New("this looks like a binary file")
	}
	e.remember(path, content)
	if len(content) == 0 {
		return "[empty file]", nil
	}
	if limit == 0 {
		limit = defaultLines
	}
	lines := strings.Split(strings.TrimSuffix(string(content), "\n"), "\n")
	if offset > len(lines) {
		return "", fmt.Errorf("offset %d is past the end; the file has %d lines", offset, len(lines))
	}
	var b strings.Builder
	i := offset - 1
	for ; i < len(lines) && i-offset+1 < limit; i++ {
		line := lines[i]
		if len(line) > maxReadBytes/2 {
			line = line[:maxReadBytes/2] + " [... line truncated ...]"
		}
		if b.Len()+len(line) > maxReadBytes {
			break
		}
		fmt.Fprintf(&b, "%d\t%s\n", i+1, line)
	}
	if i < len(lines) {
		fmt.Fprintf(&b, "[lines %d-%d of %d; continue with offset %d]", offset, i, len(lines), i+1)
	}
	return strings.ToValidUTF8(b.String(), "\uFFFD"), nil
}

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
				Detail:    outsideNote(inside) + prefixLines("+ ", in.Content),
				Ask:       true,
				AlwaysKey: changeKey(inside),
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
				Detail:    outsideNote(inside) + prefixLines("- ", in.OldText) + prefixLines("+ ", in.NewText),
				Ask:       true,
				AlwaysKey: changeKey(inside),
				Run: func(context.Context) (string, error) {
					updated, mode, err := apply()
					if err != nil {
						return "", err
					}
					if err := os.WriteFile(path, []byte(updated), mode); err != nil {
						return "", err
					}
					e.remember(path, []byte(updated))
					return "Edited " + e.display(path), nil
				},
			}, nil
		},
	}
}

func changeKey(inside bool) string {
	if inside {
		return "file changes in the working directory"
	}
	return ""
}

func outsideNote(inside bool) string {
	if inside {
		return ""
	}
	return "! This path is outside the working directory.\n"
}

func prefixLines(prefix, s string) string {
	if s == "" {
		return ""
	}
	return prefix + strings.ReplaceAll(strings.TrimSuffix(s, "\n"), "\n", "\n"+prefix) + "\n"
}
