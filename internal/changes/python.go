package changes

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The viewer's text came from Python, whose str methods differ from Go's strings package at the
// edges; these keep the documents as the Python built them.

// splitLines splits s as Python's str.splitlines does, at \v, \f, \x1c to \x1e, \x85, \u2028 and
// \u2029 as well as at \n, \r and \r\n.
func splitLines(s string, keepEnds bool) []string {
	var lines []string
	start := 0
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		end := i + size
		switch r {
		case '\r':
			if end < len(s) && s[end] == '\n' {
				end++
			}
		case '\n', '\v', '\f', 0x1c, 0x1d, 0x1e, 0x85, 0x2028, 0x2029:
		default:
			i = end
			continue
		}
		if keepEnds {
			lines = append(lines, s[start:end])
		} else {
			lines = append(lines, s[start:i])
		}
		start, i = end, end
	}
	if start < len(s) {
		lines = append(lines, s[start:])
	}
	return lines
}

// splitByteLines splits as Python's bytes.splitlines does: at \n, \r and \r\n only.
func splitByteLines(b []byte) [][]byte {
	var lines [][]byte
	start := 0
	for i := 0; i < len(b); i++ {
		if b[i] != '\n' && b[i] != '\r' {
			continue
		}
		lines = append(lines, b[start:i])
		if b[i] == '\r' && i+1 < len(b) && b[i+1] == '\n' {
			i++
		}
		start = i + 1
	}
	if start < len(b) {
		lines = append(lines, b[start:])
	}
	return lines
}

// universalNewlines turns \r\n and \r into \n, as Python's subprocess does to text it reads.
func universalNewlines(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
}

func isPythonSpace(r rune) bool {
	return unicode.IsSpace(r) || r >= 0x1c && r <= 0x1f
}

func strip(s string) string      { return strings.TrimFunc(s, isPythonSpace) }
func rightStrip(s string) string { return strings.TrimRightFunc(s, isPythonSpace) }
func runeCount(s string) int     { return utf8.RuneCountInString(s) }
func spaces(count int) string    { return strings.Repeat(" ", max(count, 0)) }
func leftJustify(s string, width int) string {
	return s + spaces(width-runeCount(s))
}

// prefixRunes is s[:n] in Python: its first n runes, or with n negative all but its last -n.
func prefixRunes(s string, n int) string {
	if n < 0 {
		n += runeCount(s)
	}
	return s[:runeOffset(s, n)]
}

// suffixRunes is s[-n:] in Python for n of 1 or more: its last n runes.
func suffixRunes(s string, n int) string {
	return s[runeOffset(s, runeCount(s)-n):]
}

// runeOffset is where s's rune n starts, counting a byte that isn't UTF-8 as a rune.
func runeOffset(s string, n int) int {
	count := 0
	for i := range s {
		if count >= n {
			return i
		}
		count++
	}
	return len(s)
}

// comparePaths orders paths as Python orders pathlib paths: by their components, so /a/b comes
// before /a-b.
func comparePaths(a, b string) int {
	return slices.Compare(strings.Split(a, "/"), strings.Split(b, "/"))
}

// isWithin is pathlib's is_relative_to: whether path is dir or under it, by their text alone.
func isWithin(path, dir string) bool {
	path, dir = filepath.Clean(path), filepath.Clean(dir)
	return path == dir || strings.HasPrefix(path, strings.TrimSuffix(dir, "/")+"/")
}

// withSuffix is pathlib's with_suffix: path with its extension replaced by suffix.
func withSuffix(path, suffix string) string {
	return strings.TrimSuffix(path, filepath.Ext(path)) + suffix
}

// tildePath is path with the home directory it starts with written as ~.
func tildePath(path string) string {
	home, err := os.UserHomeDir()
	if err != nil {
		return path
	}
	if home = filepath.Clean(home); path == home || strings.HasPrefix(path, home+"/") {
		return "~" + path[len(home):]
	}
	return path
}
