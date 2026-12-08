package ui

import (
	"strings"
	"unicode"

	"github.com/charmbracelet/x/ansi"
)

// DisplayWidth is how many columns text takes on screen.
func DisplayWidth(text string) int { return ansi.StringWidth(text) }

func isWrapSpace(r rune) bool {
	return r == ' ' || r == '\t' || r == '\n' || r == '\v' || r == '\f' || r == '\r'
}

func isWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r) || unicode.Is(unicode.Pc, r)
}

func isLetterRune(r rune) bool { return isWordRune(r) && !unicode.IsDigit(r) }

func isWordPunctuation(r rune) bool { return isWordRune(r) || strings.ContainsRune(`!"'&.,?`, r) }

// wrapChunks splits text as Python's textwrap does with break_on_hyphens: runs of whitespace,
// em-dashes between words, and words, a hyphenated word split after each hyphen between letters.
func wrapChunks(text []rune) [][]rune {
	at := func(i int) rune {
		if i < 0 || i >= len(text) {
			return 0
		}
		return text[i]
	}
	// From i, two or more hyphens and then a word character.
	emDashAt := func(i int) bool {
		j := i
		for at(j) == '-' {
			j++
		}
		return j-i >= 2 && isWordRune(at(j))
	}
	var chunks [][]rune
	for p := 0; p < len(text); {
		end := p
		switch {
		case isWrapSpace(text[p]):
			for end < len(text) && isWrapSpace(text[end]) {
				end++
			}
		case text[p] == '-' && isWordPunctuation(at(p-1)) && emDashAt(p):
			for at(end) == '-' {
				end++
			}
		default:
			for e := p + 1; ; e++ {
				hyphenAfterLetters := at(e) == '-' &&
					(isLetterRune(at(e-2)) && isLetterRune(at(e-1)) || isLetterRune(at(e-3)) && at(e-2) == '-' && isLetterRune(at(e-1))) &&
					isLetterRune(at(e+1)) && (isLetterRune(at(e+2)) || at(e+2) == '-' && isLetterRune(at(e+3)))
				if hyphenAfterLetters {
					end = e + 1
					break
				}
				if e >= len(text) || isWrapSpace(text[e]) || isWordPunctuation(at(e-1)) && emDashAt(e) {
					end = e
					break
				}
			}
		}
		chunks = append(chunks, text[p:end])
		p = end
	}
	return chunks
}

func expandTabs(text string) string {
	if !strings.Contains(text, "\t") {
		return text
	}
	var out strings.Builder
	column := 0
	for _, r := range text {
		switch r {
		case '\t':
			spaces := 8 - column%8
			out.WriteString(strings.Repeat(" ", spaces))
			column += spaces
		case '\n', '\r':
			out.WriteRune(r)
			column = 0
		default:
			out.WriteRune(r)
			column++
		}
	}
	return out.String()
}

func isBlank(chunk []rune) bool {
	for _, r := range chunk {
		if !unicode.IsSpace(r) {
			return false
		}
	}
	return true
}

func runesWidth(chunk []rune) int { return DisplayWidth(string(chunk)) }

// Wrap breaks text into rows of at most width columns, as Python's textwrap.wrap does: whitespace
// becomes spaces, rows after the first start with subsequentIndent, a word too long for a row is
// cut, after a hyphen where it can be. Text of only whitespace gives no rows.
func Wrap(text string, width int, subsequentIndent string) []string {
	text = expandTabs(text)
	runes := []rune(text)
	for i, r := range runes {
		if isWrapSpace(r) {
			runes[i] = ' '
		}
	}
	chunks := wrapChunks(runes)
	// Reversed, so the next chunk is the last.
	for i, j := 0, len(chunks)-1; i < j; i, j = i+1, j-1 {
		chunks[i], chunks[j] = chunks[j], chunks[i]
	}
	var lines []string
	for len(chunks) > 0 {
		var line [][]rune
		lineWidth := 0
		indent := ""
		if len(lines) > 0 {
			indent = subsequentIndent
		}
		room := width - DisplayWidth(indent)
		// A row starts with no whitespace, except the text's first.
		if isBlank(chunks[len(chunks)-1]) && len(lines) > 0 {
			chunks = chunks[:len(chunks)-1]
		}
		for len(chunks) > 0 {
			chunkWidth := runesWidth(chunks[len(chunks)-1])
			if lineWidth+chunkWidth > room {
				break
			}
			line = append(line, chunks[len(chunks)-1])
			chunks = chunks[:len(chunks)-1]
			lineWidth += chunkWidth
		}
		if len(chunks) > 0 && runesWidth(chunks[len(chunks)-1]) > room {
			line = cutLongWord(&chunks, line, lineWidth, room)
		}
		if len(line) > 0 && isBlank(line[len(line)-1]) {
			line = line[:len(line)-1]
		}
		if len(line) > 0 {
			var row strings.Builder
			row.WriteString(indent)
			for _, chunk := range line {
				row.WriteString(string(chunk))
			}
			lines = append(lines, row.String())
		}
	}
	return lines
}

// cutLongWord puts as much of the next chunk on the row as fits, cut after its last hyphen that
// fits if anything but hyphens comes before it.
func cutLongWord(chunks *[][]rune, line [][]rune, lineWidth, room int) [][]rune {
	spaceLeft := room - lineWidth
	if room < 1 {
		spaceLeft = 1
	}
	chunk := (*chunks)[len(*chunks)-1]
	end, used := 0, 0
	for end < len(chunk) && used+runesWidth(chunk[end:end+1]) <= spaceLeft {
		used += runesWidth(chunk[end : end+1])
		end++
	}
	if end == 0 && len(line) == 0 {
		// A character wider than the row still goes on it, or nothing would.
		end = 1
	}
	if end < len(chunk) {
		hyphen := -1
		for i := end - 1; i > 0; i-- {
			if chunk[i] == '-' {
				hyphen = i
				break
			}
		}
		if hyphen > 0 && strings.Trim(string(chunk[:hyphen]), "-") != "" {
			end = hyphen + 1
		}
	}
	(*chunks)[len(*chunks)-1] = chunk[end:]
	if len(chunk[end:]) == 0 {
		*chunks = (*chunks)[:len(*chunks)-1]
	}
	return append(line, chunk[:end])
}
