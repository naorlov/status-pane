package ui

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"pitwall/internal/memo"
	"pitwall/internal/plans"
)

// Mark the words where a changed line differs from its pair; drawn as changedWordsAttr says, never shown.
const (
	ChangedSpanStart = "\x0e"
	ChangedSpanEnd   = "\x0f"
)

// Link is a URL on a row, from rune Start to End of its text; a URL wrapped onto several rows is given whole on each.
type Link struct {
	Start, End int
	URL        string
}

// Row is a line as drawn: its text and attributes, its @N label in the left gutter and note in
// the right margin, and what its wrapped rows start with, when not plain indent.
type Row struct {
	Text          string
	Attr          Attr
	Label         string
	MarginNote    string
	HangingIndent *string
	Links         []Link
	// PrewrappedRows, when given, are the rows it is drawn as, already laid out to fit; Text is then the first.
	PrewrappedRows []string
	// PrewrappedLinks are the links on each of PrewrappedRows.
	PrewrappedLinks [][]Link
	// ChangeBar draws a bar in the gutter, on every row the line wraps onto, where no label is: a line
	// of the plan changed since the version the user read.
	ChangeBar bool
	// Colours are the parts of the text drawn in colours of their own: a code block's syntax.
	Colours []ColourSpan
	// IsOldText has the words that changed drawn on red rather than green, where the row has no colour
	// pair of its own: a line's text before a comment changed it.
	IsOldText bool
	// CentredWidth is the columns a table's or a code block's row takes, which a wide pane centres apart from
	// the text's column.
	CentredWidth int
	// CodeWithoutBoxDrawing marks a code block's row with no box characters in its block, which a wide
	// pane indents from the text's column rather than centres, while its block fits that column.
	CodeWithoutBoxDrawing bool
}

var spanMarksRemover = strings.NewReplacer(ChangedSpanStart, "", ChangedSpanEnd, "")

func withoutSpanMarks(text string) string { return spanMarksRemover.Replace(text) }

var urlPattern = regexp.MustCompile("https?://[^\\s<>\"'`\\x00-\\x1f\\x7f\\x{2500}-\\x{257f}]+")

var closingBrackets = map[rune]rune{')': '(', ']': '[', '}': '{'}

// URLsIn finds each http(s) URL in text, as rune ranges, without the punctuation that ends a
// sentence after it or a bracket closed around it.
func URLsIn(text string) []Link {
	var found []Link
	for _, match := range urlPattern.FindAllStringIndex(text, -1) {
		url := text[match[0]:match[1]]
		for url != "" {
			last := rune(url[len(url)-1])
			opening, isClosing := closingBrackets[last]
			if !strings.ContainsRune(".,;:!?*", last) && !(isClosing && strings.Count(url, string(last)) > strings.Count(url, string(opening))) {
				break
			}
			url = url[:len(url)-1]
		}
		if len(url) > strings.Index(url, "//")+2 {
			start := utf8.RuneCountInString(text[:match[0]])
			found = append(found, Link{start, start + utf8.RuneCountInString(url), url})
		}
	}
	return found
}

// findLinkSpans finds the targets' texts in text, in order, as links to their URLs, up to the first not
// found, so the rest can be looked for in the next cell of a table row; changed-span marks don't
// count, as draw leaves them out.
func findLinkSpans(text string, targets []plans.MarkdownLink) []Link {
	runes := []rune(withoutSpanMarks(text))
	var links []Link
	position := 0
	for _, target := range targets {
		found := strings.Index(string(runes[position:]), target.Text)
		if target.Text == "" || found < 0 {
			break
		}
		start := position + utf8.RuneCountInString(string(runes[position:])[:found])
		position = start + utf8.RuneCountInString(target.Text)
		links = append(links, Link{start, position, target.URL})
	}
	return links
}

// wrappedLinks gives, for each row text was wrapped into, the URLs it shows, and the parts of
// lineLinks, the links the line already carries; rows after the first start with indent. Changed-span marks count in
// neither, as draw leaves them out.
func wrappedLinks(text string, parts []string, indent string, lineLinks []Link) [][]Link {
	text = withoutSpanMarks(text)
	links := make([][]Link, len(parts))
	urls := URLsIn(text)
	for _, link := range lineLinks {
		if !slices.ContainsFunc(urls, func(url Link) bool { return url.Start == link.Start && url.End == link.End }) {
			urls = append(urls, link)
		}
	}
	if len(urls) == 0 {
		return links
	}
	for i, row := range rowRanges(text, parts, indent) {
		for _, url := range urls {
			if row.found && url.Start < row.end && url.End > row.start {
				links[i] = append(links[i], Link{row.lead + max(url.Start, row.start) - row.start, row.lead + min(url.End, row.end) - row.start, url.URL})
			}
		}
	}
	return links
}

// wrappedColours gives, for each row text was wrapped into, the parts of the line's coloured spans on it.
func wrappedColours(text string, parts []string, indent string, colours []ColourSpan) [][]ColourSpan {
	rowColours := make([][]ColourSpan, len(parts))
	for i, row := range rowRanges(withoutSpanMarks(text), parts, indent) {
		for _, colour := range colours {
			if row.found && colour.Start < row.end && colour.End > row.start {
				rowColours[i] = append(rowColours[i], ColourSpan{row.lead + max(colour.Start, row.start) - row.start, row.lead + min(colour.End, row.end) - row.start, colour.Attr})
			}
		}
	}
	return rowColours
}

// rowRange is the runes of a line that a row it was wrapped into shows, from start to end, after
// lead runes of indent; found is false for a row not found in the line.
type rowRange struct {
	start, end, lead int
	found            bool
}

// rowRanges finds each row text, without changed-span marks, was wrapped into; rows after the first start with indent.
func rowRanges(text string, parts []string, indent string) []rowRange {
	ranges := make([]rowRange, len(parts))
	runes := []rune(text)
	position := 0
	for i, part := range parts {
		row := []rune(withoutSpanMarks(part))
		lead := 0
		if i > 0 && strings.HasPrefix(string(row), indent) {
			lead = utf8.RuneCountInString(indent)
		}
		found := strings.Index(string(runes[min(position, len(runes)):]), string(row[lead:]))
		if found < 0 {
			// Tabs, which wrapping expands, leave a row unmatched.
			continue
		}
		start := position + utf8.RuneCountInString(string(runes[position:])[:found])
		position = start + len(row) - lead
		ranges[i] = rowRange{start, position, lead, true}
	}
	return ranges
}

// indentWidth is how many whitespace characters text starts with.
func indentWidth(text string) int {
	return utf8.RuneCountInString(text) - utf8.RuneCountInString(strings.TrimLeftFunc(text, unicode.IsSpace))
}

type wrappedLineKey struct {
	text, indent string
	width        int
}

type wrappedLine struct {
	parts []string
	links [][]Link
}

// The rows of each line, kept since a frame wraps every line again, though few have changed.
var wrappedLineCache = memo.New[wrappedLineKey, wrappedLine](10000)

func wrapLine(key wrappedLineKey) wrappedLine {
	parts := Wrap(key.text, key.width-1, key.indent)
	if len(parts) == 0 {
		parts = []string{""}
	}
	return wrappedLine{parts, wrappedLinks(key.text, parts, key.indent, nil)}
}

// Wrapped is the lines as rows that fit width; a line's label and margin note stay with its first
// row. sources, if given, gets the index of the line each row comes from.
func Wrapped(lines []Row, width int, sources *[]int) []Row {
	var rows []Row
	for index, line := range lines {
		indent := strings.Repeat(" ", indentWidth(line.Text)+2)
		if line.HangingIndent != nil {
			indent = *line.HangingIndent
		}
		parts, links := line.PrewrappedRows, line.PrewrappedLinks
		if links == nil {
			links = make([][]Link, len(parts))
		}
		if parts == nil {
			wrapped := wrappedLineCache.Get(wrappedLineKey{text: line.Text, indent: indent, width: width}, wrapLine)
			// The changed spans below are closed and reopened in the rows, so not in the cached ones.
			parts, links = slices.Clone(wrapped.parts), wrapped.links
			// The cache goes by the text alone, so a line's own links are laid on its rows here.
			if len(line.Links) > 0 {
				links = wrappedLinks(line.Text, parts, indent, line.Links)
			}
		}
		var colours [][]ColourSpan
		if len(line.Colours) > 0 {
			colours = wrappedColours(line.Text, parts, indent, line.Colours)
		}
		for i := 0; i < len(parts)-1; i++ {
			// A changed span that goes on to the next row ends on this one and starts again there.
			if strings.LastIndex(parts[i], ChangedSpanStart) > strings.LastIndex(parts[i], ChangedSpanEnd) {
				parts[i] += ChangedSpanEnd
				if strings.HasPrefix(parts[i+1], indent) {
					parts[i+1] = indent + ChangedSpanStart + parts[i+1][len(indent):]
				} else {
					parts[i+1] = ChangedSpanStart + parts[i+1]
				}
			}
		}
		for i, part := range parts {
			var rowColours []ColourSpan
			if colours != nil {
				rowColours = colours[i]
			}
			if i == 0 {
				first := line
				first.Text, first.Links, first.Colours, first.PrewrappedRows, first.PrewrappedLinks = part, links[0], rowColours, nil, nil
				rows = append(rows, first)
			} else {
				rows = append(rows, Row{Text: part, Attr: line.Attr, Links: links[i], Colours: rowColours, ChangeBar: line.ChangeBar, IsOldText: line.IsOldText, CentredWidth: line.CentredWidth, CodeWithoutBoxDrawing: line.CodeWithoutBoxDrawing})
			}
			if sources != nil {
				*sources = append(*sources, index)
			}
		}
	}
	return rows
}
