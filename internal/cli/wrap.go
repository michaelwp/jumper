package cli

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/width"
)

// runeWidth is the number of terminal columns r takes.
func runeWidth(r rune) int {
	if unicode.In(r, unicode.Mn, unicode.Me, unicode.Cf) {
		return 0
	}
	switch width.LookupRune(r).Kind() {
	case width.EastAsianWide, width.EastAsianFullwidth:
		return 2
	}
	return 1
}

// nextCell splits off the first character of s, or a whole color sequence,
// which has no width.
func nextCell(s string) (cell string, columns int) {
	if strings.HasPrefix(s, "\x1b[") {
		if i := strings.IndexByte(s, 'm'); i > 0 {
			return s[:i+1], 0
		}
	}
	r, n := utf8.DecodeRuneInString(s)
	return s[:n], runeWidth(r)
}

func textWidth(s string) int {
	total := 0
	for s != "" {
		cell, n := nextCell(s)
		total += n
		s = s[len(cell):]
	}
	return total
}

// wrapOnce splits s when it is wider than columns, after a word if possible.
// Colors and the indentation go on in the rest.
func wrapOnce(s string, columns int) (row, rest string, wrapped bool) {
	used, breakAt := 0, 0
	style, breakStyle := "", ""
	words := false // something other than spaces came before
	for i := 0; i < len(s); {
		cell, n := nextCell(s[i:])
		if strings.HasPrefix(cell, "\x1b") {
			if style = cell; cell == reset {
				style = ""
			}
		}
		if used+n > columns && i > 0 {
			at, st := i, style
			if cell != " " && breakAt > 0 {
				at, st = breakAt, breakStyle
			}
			row, rest = s[:at], strings.TrimLeft(s[at:], " ")
			if rest != "" {
				rest = strings.Repeat(" ", indent(s, columns)) + rest
			}
			if st != "" {
				row += reset
				rest = st + rest
			}
			return row, rest, true
		}
		used += n
		i += len(cell)
		if cell == " " {
			if words {
				breakAt, breakStyle = i, style
			}
		} else if n > 0 {
			words = true
		}
	}
	return s, "", false
}

// wrap splits one line into rows of at most the given width.
func wrap(s string, columns int) []string {
	var rows []string
	for {
		row, rest, wrapped := wrapOnce(s, columns)
		rows = append(rows, row)
		if !wrapped {
			return rows
		}
		s = rest
	}
}

// indent is the number of spaces s starts with, up to half of the columns.
func indent(s string, columns int) int {
	if columns < 8 {
		return 0
	}
	n := 0
	for n < columns/2 && s != "" {
		cell, width := nextCell(s)
		if width > 0 {
			if cell != " " {
				break
			}
			n++
		}
		s = s[len(cell):]
	}
	return n
}
