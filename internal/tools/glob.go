package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
)

func (e *Env) glob() Tool {
	req := []string{"pattern"}
	return Tool{
		Name: "glob",
		Description: "List files whose path matches a pattern, such as *.go or src/**/*.ts. Supports *, ? and **. " +
			"In a git repository, ignored files are left out.",
		Properties: map[string]any{
			"pattern": str("Pattern to match. Without a slash it matches file names at any depth"),
			"path":    str("Directory to search. Default: the working directory"),
		},
		Required: req,
		Plan: func(raw json.RawMessage) (*Call, error) {
			var in struct {
				Pattern string `json:"pattern"`
				Path    string `json:"path"`
			}
			if err := decode(raw, req, &in); err != nil {
				return nil, err
			}
			re, err := globRegexp(in.Pattern)
			if err != nil {
				return nil, err
			}
			dir, inside, err := e.resolve(in.Path)
			if err != nil {
				return nil, err
			}
			return &Call{
				Summary: fmt.Sprintf("glob %s in %s", in.Pattern, e.display(dir)), Detail: outsideNote(inside),
				ReadOnly: true, Ask: !inside,
				Run: func(ctx context.Context) (string, error) {
					files, err := listFiles(ctx, dir)
					if err != nil {
						return "", err
					}
					var out capped
					for _, f := range files {
						if re.MatchString(filepath.ToSlash(f)) {
							fmt.Fprintln(&out, e.display(filepath.Join(dir, f)))
						}
					}
					if len(out.head) == 0 {
						return "No files matched", nil
					}
					return out.String(), nil
				},
			}, nil
		},
	}
}
