package ui

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	// Columns at the pane's left edge for an item's @N label, kept blank while items are unlabelled.
	LabelGutterWidth = 4
	// ChangedLineBar marks, in the gutter, a line of the plan changed since the version the user last read.
	ChangedLineBar = "▎"
	// CodeBlockIndent is how far right of the text's column a wide pane starts a code block that fits it.
	CodeBlockIndent = 4
	// Columns at the pane's right edge for a margin note, kept blank when there is none.
	RightMarginWidth = 4
	// An item's mark and the space after it.
	MarkWidth = 2
	// A side-by-side diff row starts with it after its indent, and divides its halves with the divider.
	SideBySideMark    = " "
	SideBySideDivider = " │ "
	// ReadingWidth is the most columns a text view's prose is wrapped to: on a wider pane the text keeps
	// to a column that wide, centred, and a table or a code block takes the width it needs, centred on
	// the same middle.
	ReadingWidth = 100
)

// readingColumn is where the text goes in a body width columns wide, its gutter included: indent
// columns in from the body's left edge, and textWidth columns wide.
func readingColumn(width int) (indent, textWidth int) {
	textWidth = width - LabelGutterWidth - 1
	if textWidth <= ReadingWidth {
		return 0, textWidth
	}
	return (textWidth - ReadingWidth) / 2, ReadingWidth
}

// RequestMarks are a request's marks: ▶ while queued, ▷ once delivered.
var RequestMarks = [2]string{"▶", "▷"}

// The +/− counts at the end of a line of the changes view, drawn green and red; glued to it with a
// no-break space, which Go's \s leaves out.
var changeCountsPattern = regexp.MustCompile(`·[\s\x{a0}](\+\d+)[\s\x{a0}](−\d+)$`)

var shortHashPattern = regexp.MustCompile(`\b[0-9a-z]{8}\b`)

type Segment struct {
	Text string
	Attr Attr
}

// HeaderRow is a row above the body, of segments each with its own attributes, such as the tab bar.
type HeaderRow []Segment

type BottomRow struct {
	Text       string
	Attr       Attr
	MarginNote string
}

// ShownRow is a row drawn in the body, with its index in the body, or -1 for a row pinned in copy.
type ShownRow struct {
	Row
	Index int
}

func isDivider(text string) bool { return text != "" && strings.Trim(text, "─") == "" }

func isHeading(row Row) bool {
	first, _ := utf8.DecodeRuneInString(row.Text)
	return row.Text != "" && !unicode.IsSpace(first)
}

// waitingOnYouSpan is where the Waiting on you rows are in body, with the requests drawn under its last item.
func waitingOnYouSpan(body []Row) (int, int, bool) {
	first, last := -1, -1
	for i, row := range body {
		if row.Attr.Pair() == WaitingColor {
			if first < 0 {
				first = i
			}
			last = i
		}
	}
	if first < 0 {
		return 0, 0, false
	}
	end := last + 1
	for end < len(body) && body[end].Attr.Pair() == QueuedColor {
		end++
	}
	return first, end, true
}

// firstUnpinnedRow is the index in body of the first row shown under the pinned ones at scroll.
func firstUnpinnedRow(body []Row, scroll, height int) int {
	start, end, ok := waitingOnYouSpan(body)
	if ok && scroll > start && end-start < height/2 {
		return end + scroll - start
	}
	return scroll
}

// VisibleRows are the rows that fit height at scroll, and the index in body of the row after the
// last one shown. Once Waiting on you reaches the top, it stays there whole, if it fits in half
// the height, and the rest scrolls under it; the last heading scrolled past stays above the rest
// too. Pinned rows come before a dotted line and cover none of the rows after them.
func VisibleRows(body []Row, scroll, height int) ([]ShownRow, int) {
	start, end, ok := waitingOnYouSpan(body)
	first := firstUnpinnedRow(body, scroll, height)
	var pinned []ShownRow
	headingAreaStart := 0
	if ok && first != scroll {
		for i := start; i < end; i++ {
			pinned = append(pinned, ShownRow{body[i], i})
		}
		headingAreaStart = end
	}
	var lastHeading *Row
	for i := headingAreaStart; i < min(first, len(body)); i++ {
		if isHeading(body[i]) && body[i].Attr.Pair() != WaitingColor {
			lastHeading = &body[i]
		}
	}
	// A heading pinned right above another one would say nothing about the rows under it.
	if first < len(body) && !isHeading(body[first]) && lastHeading != nil {
		heading := *lastHeading
		heading.Attr |= Underline
		pinned = append(pinned, ShownRow{heading, -1})
	}
	if len(pinned) > 0 {
		pinned = append(pinned, ShownRow{Row{Text: strings.Repeat("┄", 200), Attr: Dim}, -1})
	}
	shown := pinned
	for i := first; i < len(body); i++ {
		shown = append(shown, ShownRow{body[i], i})
	}
	shown = shown[:min(len(shown), max(height, 0))]
	return shown, first + len(shown) - len(pinned)
}

// ScrollLimit is the scroll that brings the last row into view.
func ScrollLimit(body []Row, height int) int {
	scroll := max(len(body)-height, 0)
	for {
		if _, next := VisibleRows(body, scroll, height); next >= len(body) {
			return scroll
		}
		scroll++
	}
}

// ScrollToShow is the scroll nearest scroll that shows the rows from first to last.
func ScrollToShow(body []Row, first, last, scroll, height int) int {
	for scroll > 0 && firstUnpinnedRow(body, scroll, height) > first {
		scroll--
	}
	limit := ScrollLimit(body, height)
	for scroll < limit {
		if _, next := VisibleRows(body, scroll, height); next > last {
			break
		}
		scroll++
	}
	return scroll
}

// ScrollToCentre is the scroll that puts row selected in the middle of height: the row moves down
// to the middle while the top of body is shown, the text scrolls under it after that, and the row
// moves on once the end of body is shown.
func ScrollToCentre(body []Row, selected, scroll, height int) int {
	limit := ScrollLimit(body, height)
	scroll = max(0, min(selected-height, limit))
	for scroll < limit {
		shown, _ := VisibleRows(body, scroll, height)
		position := height
		for y, row := range shown {
			if row.Index == selected {
				position = y
				break
			}
		}
		if position <= height/2 {
			break
		}
		scroll++
	}
	return scroll
}

// UsableWidth is the pane's width less the right margin; the drawing already leaves the last column unwritten.
func UsableWidth(width int) int { return width - (RightMarginWidth - 1) }

// drawMarginNote draws a margin note right of textEnd, the column after the text.
func drawMarginNote(screen *Screen, y, textEnd int, marginNote string, attr Attr) {
	if marginNote != "" {
		// Like a label in the gutter, a margin note keeps a blank column between it and the text.
		screen.AddStr(y, textEnd+1, rightJustify(marginNote, RightMarginWidth-1), attr)
	}
}

func rightJustify(text string, width int) string {
	return strings.Repeat(" ", max(width-DisplayWidth(text), 0)) + text
}

func leftJustify(text string, width int) string {
	return text + strings.Repeat(" ", max(width-DisplayWidth(text), 0))
}

// LinkPiece is a piece of a URL drawn on the screen, at row Y from column X.
type LinkPiece struct {
	Y, X int
	Text string
	URL  string
}

type DrawOptions struct {
	// A line's closing +/− counts drawn green and red, as the changes view has them.
	ColourCounts bool
	// Columns left of the body, for the list beside it: the Changes tab's files, or the list of plans.
	ListWidth int
	// Each short hash with that many of its first characters bold.
	UniquePrefixLengths map[string]int
	// Gets each piece of a URL drawn.
	LinkPieces *[]LinkPiece
	// The text keeps to the reading column on a wide pane, as every tab's but the Changes tab's does.
	KeepToReadingColumn bool
}

func columnOf(runes []rune, index int) int {
	return DisplayWidth(string(runes[:min(index, len(runes))]))
}

// Draw draws the body from row scroll between the fixed header rows and the fixed rows at the
// bottom, with the rows VisibleRows pins, and returns the rows drawn.
func Draw(screen *Screen, body []Row, bottom []BottomRow, scroll int, headerRows []HeaderRow, options DrawOptions) []ShownRow {
	height, width := screen.Height, UsableWidth(screen.Width)
	drawDivider := func(y int, attr Attr) {
		// A rule runs to the pane's edge, over the right margin too, so it never stops short of it.
		screen.AddStr(y, 0, strings.Repeat("─", screen.Width), attr)
	}
	for y, row := range headerRows {
		if len(row) == 1 && isDivider(row[0].Text) {
			drawDivider(y, row[0].Attr)
			continue
		}
		x := 0
		for _, part := range row {
			if x < width-1 {
				screen.AddNStr(y, x, part.Text, width-1-x, part.Attr)
			}
			x += DisplayWidth(part.Text)
		}
	}
	shown, nextHidden := VisibleRows(body, scroll, height-len(bottom)-len(headerRows))
	bodyWidth := width - options.ListWidth
	indent, textWidth := 0, bodyWidth-LabelGutterWidth-1
	if options.KeepToReadingColumn {
		indent, textWidth = readingColumn(bodyWidth)
	}
	wide := options.KeepToReadingColumn && bodyWidth-LabelGutterWidth-1 > ReadingWidth
	for i, row := range shown {
		y := len(headerRows) + i
		// The row's gutter starts at left, and its text ends before right.
		left := options.ListWidth + indent
		right := left + LabelGutterWidth + textWidth
		if row.CentredWidth > 0 && wide {
			switch {
			case row.CodeWithoutBoxDrawing && row.CentredWidth+CodeBlockIndent <= textWidth:
				left, right = left+CodeBlockIndent, width-1
			case row.CodeWithoutBoxDrawing && row.CentredWidth <= textWidth:
				right = width - 1
			default:
				left, right = options.ListWidth+max(bodyWidth-LabelGutterWidth-1-row.CentredWidth, 0)/2, width-1
			}
		}
		gutter := left + LabelGutterWidth
		// The indent, and the mark of an underlined line, are drawn without the underline: under a
		// mark from a fallback font it sits at another height than under the text.
		trimmed := strings.TrimLeftFunc(row.Text, unicode.IsSpace)
		first, _ := utf8.DecodeRuneInString(trimmed)
		plainWidth := indentWidth(row.Text)
		if row.Attr&Underline != 0 && (string(first) == RequestMarks[0] || string(first) == RequestMarks[1]) {
			plainWidth += MarkWidth
		}
		spansText := row.Text
		text := []rune(withoutSpanMarks(row.Text))
		if options.LinkPieces != nil {
			for _, link := range row.Links {
				*options.LinkPieces = append(*options.LinkPieces, LinkPiece{y, gutter + columnOf(text, link.Start), string(text[link.Start:min(link.End, len(text))]), link.URL})
			}
		}
		plain := string(text[:min(plainWidth, len(text))])
		screen.AddNStr(y, gutter, plain, max(right-gutter, 0), row.Attr&^Underline)
		plainColumns := DisplayWidth(plain)
		screen.AddNStr(y, gutter+plainColumns, string(text[min(plainWidth, len(text)):]), max(right-gutter-plainColumns, 0), row.Attr)
		for _, colour := range row.Colours {
			if x := gutter + columnOf(text, colour.Start); colour.Start < len(text) && x < right {
				screen.AddNStr(y, x, string(text[colour.Start:min(colour.End, len(text))]), right-x, row.Attr&^(ColorMask|Dim)|colour.Attr)
			}
		}
		drawChangedSpans(screen, y, gutter, right+1, spansText, changedWordsAttr(row.Row))
		textString := string(text)
		if counts := changeCountsPattern.FindStringSubmatchIndex(textString); options.ColourCounts && strings.HasPrefix(textString, "  "+SideBySideMark) && strings.Contains(textString, SideBySideDivider) {
			drawSideBySideColours(screen, y, gutter, right+1, text, row.Attr)
		} else if options.ColourCounts && counts != nil {
			for group, pair := range map[int]int{1: AddedColor, 2: ContradictedColor} {
				x := gutter + DisplayWidth(textString[:counts[2*group]])
				if x < right {
					screen.AddNStr(y, x, textString[counts[2*group]:counts[2*group+1]], right-x, row.Attr.WithPair(pair))
				}
			}
		}
		if options.UniquePrefixLengths != nil {
			for _, found := range shortHashPattern.FindAllStringIndex(textString, -1) {
				hash := textString[found[0]:found[1]]
				x := gutter + DisplayWidth(textString[:found[0]])
				if length := options.UniquePrefixLengths[hash]; length > 0 && x < right {
					screen.AddNStr(y, x, hash[:min(length, len(hash))], right-x, row.Attr|Bold)
				}
			}
		}
		if row.Label != "" {
			screen.AddStr(y, left, rightJustify(row.Label, LabelGutterWidth-1), Pair(ItemNumberColor))
		} else if row.ChangeBar {
			// The change bar stays in the reading column's gutter beside a centred block too, unless the
			// block starts left of that gutter.
			barLeft := min(options.ListWidth+indent, left)
			screen.AddStr(y, barLeft, rightJustify(ChangedLineBar, LabelGutterWidth-1), Pair(AddedColor))
		}
		drawMarginNote(screen, y, right, row.MarginNote, Dim)
	}
	// The scroll arrows give way to a label that fills the gutter.
	if scroll > 0 && len(shown) > 0 && DisplayWidth(shown[0].Label) < LabelGutterWidth-1 {
		screen.AddStr(len(headerRows), options.ListWidth+indent, "↑", Dim)
	}
	if nextHidden < len(body) && len(shown) > 0 && DisplayWidth(shown[len(shown)-1].Label) < LabelGutterWidth-1 {
		screen.AddStr(len(headerRows)+len(shown)-1, options.ListWidth+indent, "↓", Dim)
	}
	for i, row := range bottom {
		y := height - len(bottom) + i
		if isDivider(row.Text) {
			drawDivider(y, row.Attr)
			continue
		}
		screen.AddNStr(y, 0, row.Text, width-1, row.Attr)
		drawMarginNote(screen, y, width-1, row.MarginNote, Dim)
	}
	return shown
}

// changedWordsAttr is how the words where a row differs from its pair are drawn: on a diff's coloured
// line, bright and reversed; in a plan, on green, or on red in a line's old text, selected or not.
func changedWordsAttr(row Row) Attr {
	if row.Attr.Pair() != 0 {
		return (row.Attr&^Dim | Bold) ^ Reverse
	}
	pair := AddedColor
	if row.IsOldText {
		pair = ContradictedColor
	}
	return row.Attr&^Dim | Bold | Reverse | Pair(pair)
}

// drawChangedSpans draws the words where a changed line differs from its pair in attr.
func drawChangedSpans(screen *Screen, y, gutter, width int, spansText string, attr Attr) {
	for {
		start := strings.Index(spansText, ChangedSpanStart)
		if start < 0 {
			return
		}
		end := strings.Index(spansText[start:], ChangedSpanEnd)
		if end < 0 {
			return
		}
		before := withoutSpanMarks(spansText[:start])
		x := gutter + DisplayWidth(before)
		if x < width-1 {
			screen.AddNStr(y, x, spansText[start+1:start+end], width-1-x, attr)
		}
		spansText = before + spansText[start+1:start+end] + spansText[start+end+1:]
	}
}

// drawSideBySideColours draws a side-by-side row's old half red where it was removed, the new half green where added.
func drawSideBySideColours(screen *Screen, y, gutter, width int, text []rune, attr Attr) {
	divider := utf8.RuneCountInString(string(text)[:strings.Index(string(text), SideBySideDivider)])
	halves := []struct{ start, end, pair int }{{3, divider, ContradictedColor}, {divider + utf8.RuneCountInString(SideBySideDivider), len(text), AddedColor}}
	for _, half := range halves {
		if half.start >= len(text) {
			continue
		}
		sign := text[half.start]
		x := gutter + columnOf(text, half.start)
		if (sign == '+' || sign == '-') && x < width-1 {
			screen.AddNStr(y, x, string(text[half.start:max(half.end, half.start)]), max(width-x-1, 0), attr&^(ColorMask|Dim)|Pair(half.pair))
		}
	}
}
