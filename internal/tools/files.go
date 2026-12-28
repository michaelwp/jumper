package tools

import (
	"context"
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

const maxFileBytes = 10 << 20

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

// EditsKey is the AlwaysKey of changes to files in the working directory.
const EditsKey = "file changes in the working directory"

// changeKey returns the AlwaysKey for a change to path. Some files in the
// working directory still need a question each time, because changing them can
// run programs later or loosen the rules: git's own and the protected ones.
func (e *Env) changeKey(path string, inside bool) string {
	rel, err := filepath.Rel(e.Root, path)
	if !inside || err != nil || e.isProtected(path) {
		return ""
	}
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		if strings.EqualFold(part, ".git") { // some file systems ignore case
			return ""
		}
	}
	return EditsKey
}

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
				last = f
				// The index still lists files that were deleted from the disk.
				if _, err := os.Lstat(filepath.Join(dir, f)); errors.Is(err, os.ErrNotExist) {
					continue
				}
				files = append(files, filepath.FromSlash(f))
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
