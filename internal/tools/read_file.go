package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

const (
	defaultLines = 2000
	maxReadBytes = 100_000
)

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
				Kind: Read, Ask: !inside,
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
	if len(content) == 0 {
		e.rememberWhole(path, content)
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
	start := i // of the lines that are not recorded yet
	for ; i < len(lines) && i-offset+1 < limit; i++ {
		line := lines[i]
		cut := len(line) > maxReadBytes/2
		if cut {
			line = line[:maxReadBytes/2] + " [... line truncated ...]"
		}
		if b.Len()+len(line) > maxReadBytes {
			break
		}
		fmt.Fprintf(&b, "%d\t%s\n", i+1, line)
		if cut { // the model did not see all of this line
			e.rememberLines(path, content, start, i, len(lines))
			start = i + 1
		}
	}
	e.rememberLines(path, content, start, i, len(lines))
	if i < len(lines) {
		fmt.Fprintf(&b, "[lines %d-%d of %d; continue with offset %d]", offset, i, len(lines), i+1)
	}
	return strings.ToValidUTF8(b.String(), "\uFFFD"), nil
}
