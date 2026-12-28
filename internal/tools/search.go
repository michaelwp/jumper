package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"
)

var errLimit = errors.New("limit reached")

// listFiles returns the files under dir, relative to it. In a git repository,
// ignored files are left out.
func listFiles(ctx context.Context, dir string) ([]string, error) {
	// fsmonitor is turned off because a repository's own config could use it to
	// run a program.
	cmd := exec.CommandContext(ctx, "git", "-c", "core.fsmonitor=false", "-C", dir,
		"ls-files", "-z", "--cached", "--others", "--exclude-standard")
	if out, err := cmd.Output(); err == nil {
		var files []string
		last := ""
		for _, f := range strings.Split(string(out), "\x00") {
			if f != "" && f != last {
				files = append(files, filepath.FromSlash(f))
				last = f
			}
		}
		// Nothing listed can mean that dir itself is ignored; then look directly.
		if len(files) > 0 {
			sort.Strings(files)
			return files, nil
		}
	}
	var files []string
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			if path == dir {
				return err
			}
			return nil // skip what cannot be read
		}
		if d.IsDir() {
			if path != dir && (d.Name() == ".git" || d.Name() == "node_modules") {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		files = append(files, rel)
		return nil
	})
	return files, err
}

// globRegexp supports *, ? and **. A pattern without a slash matches the file
// name at any depth.
func globRegexp(pattern string) (*regexp.Regexp, error) {
	if pattern == "" {
		return nil, errors.New("the pattern is empty")
	}
	pattern = strings.TrimPrefix(filepath.ToSlash(pattern), "./")
	if !strings.Contains(pattern, "/") {
		pattern = "**/" + pattern
	}
	var b strings.Builder
	b.WriteString("^")
	for i := 0; i < len(pattern); {
		switch {
		case strings.HasPrefix(pattern[i:], "**/"):
			b.WriteString("(?:.*/)?")
			i += 3
		case strings.HasPrefix(pattern[i:], "**"):
			b.WriteString(".*")
			i += 2
		case pattern[i] == '*':
			b.WriteString("[^/]*")
			i++
		case pattern[i] == '?':
			b.WriteString("[^/]")
			i++
		default:
			_, n := utf8.DecodeRuneInString(pattern[i:])
			b.WriteString(regexp.QuoteMeta(pattern[i : i+n]))
			i += n
		}
	}
	b.WriteString("$")
	return regexp.Compile(b.String())
}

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
				ReadOnly: true, Ask: !inside,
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
					var out capped
					matches := 0
					for _, f := range files {
						if ctx.Err() != nil {
							return "", ctx.Err()
						}
						if only != nil && !only.MatchString(filepath.ToSlash(f)) {
							continue
						}
						err := grepFile(filepath.Join(dir, f), re, func(line int, text string) error {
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
// symlinks, which could lead outside the directory that was approved.
func grepFile(path string, re *regexp.Regexp, found func(int, string) error) error {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxFileBytes {
		return nil
	}
	content, err := os.ReadFile(path)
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
