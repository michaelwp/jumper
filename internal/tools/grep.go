package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var errLimit = errors.New("limit reached")

func (e *Env) grep() Tool {
	req := []string{"pattern"}
	const maxMatches = 300
	return Tool{
		Name: "grep",
		Description: "Search file contents with a regular expression (Go RE2 syntax). Returns path:line:text. " +
			"In a git repository, ignored files are left out. Returns at most 300 matches.",
		Properties: map[string]any{
			"pattern": str("Regular expression. Start with (?i) to ignore case"),
			"path":    str("File or directory to search. Default: the working directory"),
			"glob":    str("Only search files that match this pattern, such as *.go"),
		},
		Required: req,
		Plan: func(raw json.RawMessage) (*Call, error) {
			var in struct {
				Pattern string `json:"pattern"`
				Path    string `json:"path"`
				Glob    string `json:"glob"`
			}
			if err := decode(raw, req, &in); err != nil {
				return nil, err
			}
			re, err := regexp.Compile(in.Pattern)
			if err != nil {
				return nil, err
			}
			var only *regexp.Regexp
			if in.Glob != "" {
				if only, err = globRegexp(in.Glob); err != nil {
					return nil, err
				}
			}
			path, inside, err := e.resolve(in.Path)
			if err != nil {
				return nil, err
			}
			return &Call{
				Summary: fmt.Sprintf("grep %q in %s", in.Pattern, e.display(path)), Detail: outsideNote(inside),
				Kind: Read, Ask: !inside,
				Run: func(ctx context.Context) (string, error) {
					info, err := os.Stat(path)
					if err != nil {
						return "", err
					}
					dir, files := path, []string(nil)
					if info.IsDir() {
						if files, err = listFiles(ctx, path); err != nil {
							return "", err
						}
					} else {
						dir, files = filepath.Dir(path), []string{filepath.Base(path)}
					}
					root, err := os.OpenRoot(dir)
					if err != nil {
						return "", err
					}
					defer root.Close()
					var out capped
					matches := 0
					for _, f := range files {
						if ctx.Err() != nil {
							return "", ctx.Err()
						}
						if only != nil && !only.MatchString(filepath.ToSlash(f)) {
							continue
						}
						err := grepFile(root, f, re, func(line int, text string) error {
							if matches == maxMatches {
								return errLimit
							}
							matches++
							fmt.Fprintf(&out, "%s:%d:%s\n", e.display(filepath.Join(dir, f)), line, text)
							return nil
						})
						if errors.Is(err, errLimit) {
							fmt.Fprintf(&out, "[stopped at %d matches; narrow the search]\n", maxMatches)
							break
						}
					}
					if matches == 0 {
						return "No matches", nil
					}
					return out.String(), nil
				},
			}, nil
		},
	}
}

// grepFile skips anything that is not a readable text file. It does not follow
// a symlink to a file, and root refuses folders that lead outside the directory
// that was approved.
func grepFile(root *os.Root, path string, re *regexp.Regexp, found func(int, string) error) error {
	info, err := root.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxFileBytes {
		return nil
	}
	content, err := root.ReadFile(path)
	if err != nil || bytes.IndexByte(content[:min(len(content), 8000)], 0) >= 0 {
		return nil
	}
	for i, line := range strings.Split(string(content), "\n") {
		if !re.MatchString(line) {
			continue
		}
		if len(line) > 500 {
			line = line[:500] + " [...]"
		}
		if err := found(i+1, line); err != nil {
			return err
		}
	}
	return nil
}
