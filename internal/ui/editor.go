package ui

import (
	"os"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"pitwall/internal/later"
	"pitwall/internal/plans"
)

const (
	EmptyLaterText      = "Nothing put off for later in this repo yet. Type an idea; it is saved as you type, and Enter starts the next."
	IdeasDirUnknownText = "The session's working directory isn't known yet, so neither is its repo's list."
	NoRepliesText       = "No replies yet. A question typed here that only asks for information gets its reply in this tab."
	NewPlanPrompt       = "Enter or → opens a new draft: write down your thoughts for a plan, then hand them to {agent} to make one."
	EmptyDraftHint      = "Write your thoughts here; they are saved as you type. Ctrl+A or /ready hands them to {agent} to make a plan of; after Esc, /stash puts them in the Later list and /discard throws them away."
)

// wrapSpans are where text breaks into rows, as rune offsets that cover it: at the last space that
// lets a row fit, the space ending the row; a word longer than a row is cut.
func wrapSpans(text []rune, firstWidth, restWidth int) [][2]int {
	var spans [][2]int
	start := 0
	for {
		width := restWidth
		if len(spans) == 0 {
			width = firstWidth
		}
		width = max(width, 1)
		fit, used := start, 0
		for fit < len(text) && used+DisplayWidth(string(text[fit])) <= width {
			used += DisplayWidth(string(text[fit]))
			fit++
		}
		if fit == len(text) {
			return append(spans, [2]int{start, len(text)})
		}
		end := max(fit, start+1)
		for i := fit; i > start; i-- {
			if text[i] == ' ' {
				end = i + 1
				break
			}
		}
		spans = append(spans, [2]int{start, end})
		start = end
	}
}

// editorTextIndents are where a draft line's text starts on its first row and on the rows it wraps
// onto: a list item's under its text, an indented paragraph's at its indent. drawnAsSource is for the
// caret's line, drawn as its source, where a task's checkbox takes its four columns; drawn as
// Markdown, the checkbox is one mark in the bullet's place.
func editorTextIndents(source string, drawnAsSource bool) (int, int) {
	first := 2
	if plans.HeadingPattern.MatchString(source) {
		first = 0
	}
	if item := plans.ListItemStartPattern.FindStringSubmatchIndex(source); item != nil {
		end := item[1]
		if checkbox := item[10]; !drawnAsSource && checkbox >= 0 {
			end = checkbox
		}
		return first, first + len([]rune(source[:end]))
	}
	if strings.TrimSpace(source) == "" {
		return first, first
	}
	return first, first + len(source) - len(strings.TrimLeft(source, " "))
}

// caretLineAttrs are the attributes of each rune of the caret's line: styled as its Markdown says, its marks dimmed.
func caretLineAttrs(source string, inCode bool) []Attr {
	runes := []rune(source)
	attrs := make([]Attr, len(runes))
	fill := func(start, end int, attr Attr) {
		for i := start; i < end; i++ {
			attrs[i] = attr
		}
	}
	if inCode || plans.FencePattern.MatchString(source) {
		fill(0, len(runes), Dim)
		return attrs
	}
	if heading := plans.HeadingPattern.FindStringSubmatchIndex(source); heading != nil {
		fill(0, len(runes), Bold)
		fill(0, len([]rune(source[:heading[3]])), Bold|Dim)
	} else if item := plans.ListItemStartPattern.FindStringSubmatchIndex(source); item != nil {
		fill(len([]rune(source[:item[3]])), len([]rune(source[:item[1]])), Dim)
	}
	for _, span := range plans.InlineSpans(source) {
		mark := span.MarkWidth()
		for _, start := range []int{span.Start, span.End - mark} {
			fill(start, start+mark, attrs[start]|Dim)
		}
		emphasis := Underline
		if span.Bold {
			emphasis = Bold
		}
		for i := span.Start + mark; i < span.End-mark; i++ {
			attrs[i] |= emphasis
		}
	}
	return attrs
}

// StyledRun is a piece of a row drawn with one attribute, from a column.
type StyledRun struct {
	Column int
	Text   string
	Attr   Attr
}

// EditorLayout is a draft as drawn: its rows; for the caret's line, each row's text as runs to draw
// over it; which line each row comes from; and the caret's row and column.
type EditorLayout struct {
	Rows          []Row
	CaretLineRuns map[int][]StyledRun
	LineOfRow     []int
	CaretRow      int
	CaretColumn   int
}

// MarkdownEditor edits a plan draft, or the Later tab's ideas, as lines of Markdown: its lines, the
// caret's line and column in them (in runes), and whether keys go to it. Every change is saved at once.
type MarkdownEditor struct {
	File        string
	Lines       []string
	CaretLine   int
	CaretColumn int
	HasFocus    bool
	// The column ↑↓ keep to across rows of different lengths, until the caret moves otherwise; -1 for none.
	GoalColumn int
	EmptyHint  string
	// Saves the lines, where the draft's file or the Later list's files keep them.
	save func([]string)
	// The Later tab's ideas, edited as one bullet list, each idea's details indented under it, while
	// each stays a file of its own; nil in a plan draft.
	ideas *later.List
	// Which ideas show their details; nil in a plan draft.
	folds *IdeaFolds
}

// OpenIdeasEditor edits the ideas in dir, the caret on caretFile's idea, else on the empty line after them.
func OpenIdeasEditor(dir, caretFile string) *MarkdownEditor {
	return newIdeasEditor(dir, caretFile, newIdeaFolds(dir))
}

func newIdeasEditor(dir, caretFile string, folds *IdeaFolds) *MarkdownEditor {
	list := later.NewList(dir)
	lines, caret := list.Read(caretFile, 0, 0)
	editor := &MarkdownEditor{
		File: dir, Lines: lines, CaretLine: caret.Line, CaretColumn: caret.Column, HasFocus: true, GoalColumn: -1, EmptyHint: EmptyLaterText,
		save: func(lines []string) { list.Save(lines) }, ideas: list, folds: folds,
	}
	folds.openIdeasGivenDetails(editor)
	editor.keepCaretShown()
	return editor
}

// ReadIfChanged reads the ideas again if another writer added, moved or wrote one, keeping the caret on its idea.
func (e *MarkdownEditor) ReadIfChanged() {
	lines, caret := e.ideas.ReadIfChanged(e.Lines, later.Caret{Line: e.CaretLine, Column: e.CaretColumn})
	e.Lines, e.CaretLine, e.CaretColumn = lines, caret.Line, caret.Column
	e.folds.openIdeasGivenDetails(e)
	e.keepCaretShown()
}

// CaretIdeaFile is the file of the idea the caret is in, "" on a blank line.
func (e *MarkdownEditor) CaretIdeaFile() string { return e.ideas.FileAt(e.Lines, e.CaretLine) }

func (e *MarkdownEditor) EditsIdeas() bool { return e.ideas != nil }

func OpenDraftEditor(file string) *MarkdownEditor {
	var lines []string
	if text, err := os.ReadFile(file); err == nil {
		lines = splitLines(string(text))
	}
	if len(lines) == 0 {
		lines = []string{""}
	}
	editor := &MarkdownEditor{File: file, Lines: lines, HasFocus: true, GoalColumn: -1, EmptyHint: EmptyDraftHint}
	editor.CaretLine, editor.CaretColumn = len(lines)-1, runeCount(lines[len(lines)-1])
	editor.save = func(lines []string) {
		// A draft with nothing in it has no file, and uses up no number.
		if slices.ContainsFunc(lines, func(source string) bool { return strings.TrimSpace(source) != "" }) {
			plans.SaveDraft(file, lines)
		} else if fileExists(file) {
			plans.SaveDraft(file, nil)
		}
	}
	return editor
}

func runeCount(text string) int { return len([]rune(text)) }

func (e *MarkdownEditor) line() []rune { return []rune(e.Lines[e.CaretLine]) }

func (e *MarkdownEditor) inCode(index int) bool {
	fences := 0
	for _, source := range e.Lines[:index] {
		if plans.FencePattern.MatchString(source) {
			fences++
		}
	}
	return fences%2 == 1
}

func (e *MarkdownEditor) rowSpans(index, width int) [][2]int {
	first, rest := editorTextIndents(e.Lines[index], true)
	return wrapSpans([]rune(e.Lines[index]), width-first, width-rest)
}

func (e *MarkdownEditor) caretLineRows(width int) ([][2]int, int) {
	spans := e.rowSpans(e.CaretLine, width)
	for i, span := range spans {
		if span[0] <= e.CaretColumn && e.CaretColumn < span[1] {
			return spans, i
		}
	}
	return spans, len(spans) - 1
}

func (e *MarkdownEditor) caretScreenColumn(width int) int {
	spans, row := e.caretLineRows(width)
	first, rest := editorTextIndents(e.Lines[e.CaretLine], true)
	indent := first
	if row > 0 {
		indent = rest
	}
	return indent + DisplayWidth(string(e.line()[spans[row][0]:e.CaretColumn]))
}

// PlaceCaret puts the caret on the line's row row (counted from the end when negative) at screen column.
func (e *MarkdownEditor) PlaceCaret(index, row, column, width int) {
	spans := e.rowSpans(index, width)
	if row >= 0 {
		row = max(min(row, len(spans)-1), 0)
	} else {
		row = len(spans) + max(row, -len(spans))
	}
	start, end := spans[row][0], spans[row][1]
	first, rest := editorTextIndents(e.Lines[index], true)
	if row > 0 {
		first = rest
	}
	last := end - 1
	if row == len(spans)-1 {
		last = end
	}
	runes := []rune(e.Lines[index])
	offset, used := start, 0
	for offset < end && used+DisplayWidth(string(runes[offset])) <= column-first {
		used += DisplayWidth(string(runes[offset]))
		offset++
	}
	e.CaretLine, e.CaretColumn = index, min(max(offset, start), last)
}

func (e *MarkdownEditor) Layout(width int, titlePrefix string) EditorLayout {
	layout := EditorLayout{CaretLineRuns: map[int][]StyledRun{}}
	hidden, marks := e.hiddenLines(), e.foldMarks()
	for index, source := range e.Lines {
		if hidden[index] {
			continue
		}
		inCode := e.inCode(index)
		if index == e.CaretLine && e.HasFocus {
			first, rest := editorTextIndents(source, true)
			attrs := caretLineAttrs(source, inCode)
			runes := []rune(source)
			spans, rowInLine := e.caretLineRows(width)
			layout.CaretRow, layout.CaretColumn = len(layout.Rows)+rowInLine, e.caretScreenColumn(width)
			links := URLsIn(source)
			for row, span := range spans {
				column := first
				if row > 0 {
					column = rest
				}
				var runs []StyledRun
				for offset := span[0]; offset < span[1]; {
					end := offset + 1
					for end < span[1] && attrs[end] == attrs[offset] {
						end++
					}
					runs = append(runs, StyledRun{column + DisplayWidth(string(runes[span[0]:offset])), string(runes[offset:end]), attrs[offset]})
					offset = end
				}
				layout.CaretLineRuns[len(layout.Rows)] = runs
				var rowLinks []Link
				for _, link := range links {
					if link.Start < span[1] && link.End > span[0] {
						rowLinks = append(rowLinks, Link{column + max(link.Start, span[0]) - span[0], column + min(link.End, span[1]) - span[0], link.URL})
					}
				}
				layout.Rows = append(layout.Rows, Row{Text: strings.Repeat(" ", column) + string(runes[span[0]:span[1]]), Links: rowLinks})
				layout.LineOfRow = append(layout.LineOfRow, index)
			}
			continue
		}
		var shown []Row
		if plans.FencePattern.MatchString(source) {
			shown = []Row{{Text: "  " + source, Attr: Dim}}
		} else {
			text, attr := "", Attr(0)
			if strings.TrimSpace(source) != "" {
				var style plans.Style
				text, style = plans.StyleLine(source, inCode)
				attr = styleAttr(style)
			}
			if strings.HasPrefix(source, " ") && strings.TrimSpace(source) != "" && !plans.ListItemStartPattern.MatchString(source) {
				// An indented paragraph keeps its indent, as it does under the caret.
				text = strings.Repeat(" ", len(source)-len(strings.TrimLeft(source, " "))) + text
			}
			if index == 0 && titlePrefix != "" && plans.HeadingPattern.MatchString(source) {
				text = titlePrefix + text
			}
			// Wrapped as the caret's line is, so a line keeps its shape when the caret comes to it.
			_, rest := editorTextIndents(source, false)
			indent := strings.Repeat(" ", rest)
			parts := Wrap(text, width, indent)
			if len(parts) == 0 {
				parts = []string{""}
			}
			for i, links := range wrappedLinks(text, parts, indent, nil) {
				shown = append(shown, Row{Text: parts[i], Attr: attr, Links: links})
			}
		}
		layout.Rows = append(layout.Rows, shown...)
		for range shown {
			layout.LineOfRow = append(layout.LineOfRow, index)
		}
	}
	if e.ideas != nil && e.HasFocus && strings.HasPrefix(e.Lines[e.CaretLine], "- ") {
		// The caret's line shows its bullet as the others do, not as the - it is typed as.
		row := slices.Index(layout.LineOfRow, e.CaretLine)
		for i, run := range layout.CaretLineRuns[row] {
			if run.Column == 2 && strings.HasPrefix(run.Text, "-") {
				layout.CaretLineRuns[row][i] = StyledRun{2, "•" + run.Text[1:], 0}
			}
		}
	}
	for row, index := range layout.LineOfRow {
		if row == 0 || layout.LineOfRow[row-1] != index {
			layout.Rows[row].MarginNote = marks[index]
		}
	}
	return layout
}

func (e *MarkdownEditor) afterEdit() {
	e.GoalColumn = -1
	if e.folds != nil {
		e.dropDetailsOfEmptiedFoldedIdea()
	}
	e.save(e.Lines)
	if e.folds != nil {
		e.folds.openIdeasGivenDetails(e)
	}
}

func (e *MarkdownEditor) setLine(text []rune, caret int) {
	e.Lines[e.CaretLine], e.CaretColumn = string(text), caret
}

func (e *MarkdownEditor) Insert(text string) {
	if e.ideas != nil && e.Lines[e.CaretLine] == "" && strings.TrimSpace(text) != "" {
		// Typed on an empty line at the margin, it starts an idea, a bullet like the rest.
		e.Lines[e.CaretLine], e.CaretColumn = "- ", 2
	}
	source := e.line()
	e.setLine(slices.Concat(source[:e.CaretColumn], []rune(text), source[e.CaretColumn:]), e.CaretColumn+runeCount(text))
	e.afterEdit()
}

func (e *MarkdownEditor) Enter() {
	if e.ideas != nil {
		e.enterIdea()
		return
	}
	source := e.line()
	column := e.CaretColumn
	item := plans.ListItemStartPattern.FindStringSubmatchIndex(string(source))
	itemEnd := 0
	if item != nil {
		itemEnd = runeCount(string(source)[:item[1]])
	}
	if item != nil && strings.TrimSpace(string(source[itemEnd:])) == "" {
		// Enter on an empty item ends the list.
		e.setLine(nil, 0)
		e.afterEdit()
		return
	}
	before, after := string(source[:column]), string(source[column:])
	var added []string
	caretLine, caretColumn := e.CaretLine+1, 0
	switch {
	case item != nil && column >= itemEnd:
		group := func(n int) string {
			if item[2*n] < 0 {
				return ""
			}
			return string(source)[item[2*n]:item[2*n+1]]
		}
		marker := group(2)
		if number := group(3); number != "" {
			marker = incremented(number) + group(4)
		}
		newLine := group(1) + marker + " "
		if group(5) != "" {
			newLine += "[ ] "
		}
		added = []string{newLine + strings.TrimLeftFunc(after, unicode.IsSpace)}
		caretColumn = runeCount(newLine)
	case strings.TrimSpace(before) != "" && !plans.HeadingPattern.MatchString(string(source)) && !plans.FencePattern.MatchString(string(source)) && !e.inCode(e.CaretLine):
		// A paragraph ends at a blank line; a line straight under it would be part of it.
		added = []string{"", after}
		caretLine = e.CaretLine + 2
	default:
		added = []string{after}
	}
	e.Lines = slices.Concat(e.Lines[:e.CaretLine], []string{before}, added, e.Lines[e.CaretLine+1:])
	e.CaretLine, e.CaretColumn = caretLine, caretColumn
	e.afterEdit()
}

// incremented is the list number after number, which may be written in any script's digits, as Python's int() reads them.
func incremented(number string) string {
	value := 0
	for _, digit := range number {
		// Unicode's decimal digits run 0 to 9 in blocks of ten, so a digit's value is its distance from the block's start.
		zero := digit
		for unicode.IsDigit(zero - 1) {
			zero--
		}
		value = value*10 + int(digit-zero)%10
	}
	return strconv.Itoa(value + 1)
}

func (e *MarkdownEditor) joinNext() {
	e.Lines = slices.Concat(e.Lines[:e.CaretLine], []string{e.Lines[e.CaretLine] + e.Lines[e.CaretLine+1]}, e.Lines[e.CaretLine+2:])
}

func (e *MarkdownEditor) Backspace() {
	if (e.CaretColumn == 0 || e.CaretColumn == 2 && strings.HasPrefix(e.Lines[e.CaretLine], "- ")) && e.openFoldedIdeaAt(e.CaretLine-1) {
		return
	}
	if source := e.Lines[e.CaretLine]; e.ideas != nil && e.CaretColumn == 2 && strings.HasPrefix(source, "- ") {
		// Just after the bullet: the line joins the one above, bullet and all.
		if e.CaretLine > 0 {
			above := e.Lines[e.CaretLine-1]
			e.Lines = slices.Concat(e.Lines[:e.CaretLine-1], []string{above + source[2:]}, e.Lines[e.CaretLine+1:])
			e.CaretLine, e.CaretColumn = e.CaretLine-1, runeCount(above)
			e.afterEdit()
		}
		return
	}
	if e.CaretColumn > 0 {
		source := e.line()
		e.setLine(slices.Concat(source[:e.CaretColumn-1], source[e.CaretColumn:]), e.CaretColumn-1)
	} else if e.CaretLine > 0 {
		e.CaretLine--
		e.CaretColumn = runeCount(e.Lines[e.CaretLine])
		e.joinNext()
	}
	e.afterEdit()
}

func (e *MarkdownEditor) Delete() {
	source := e.line()
	if e.CaretColumn == len(source) && e.openFoldedIdeaAt(e.CaretLine+1) {
		return
	}
	if e.CaretColumn < len(source) {
		e.setLine(slices.Concat(source[:e.CaretColumn], source[e.CaretColumn+1:]), e.CaretColumn)
	} else if e.CaretLine < len(e.Lines)-1 {
		e.joinNext()
	}
	e.afterEdit()
}

func (e *MarkdownEditor) DeleteWord() {
	if e.CaretColumn == 0 {
		e.Backspace()
		return
	}
	source := e.line()
	before := []rune(strings.TrimRightFunc(string(source[:e.CaretColumn]), unicode.IsSpace))
	kept := before[:lastSpace(before)+1]
	e.setLine(slices.Concat(kept, source[e.CaretColumn:]), len(kept))
	e.afterEdit()
}

func lastSpace(runes []rune) int {
	for i := len(runes) - 1; i >= 0; i-- {
		if runes[i] == ' ' {
			return i
		}
	}
	return -1
}

// KillLine deletes the rest of the line, or with nothing after the caret, joins the next line to it.
func (e *MarkdownEditor) KillLine() {
	source := e.line()
	if e.CaretColumn == len(source) && e.openFoldedIdeaAt(e.CaretLine+1) {
		return
	}
	if e.CaretColumn < len(source) {
		e.setLine(source[:e.CaretColumn], e.CaretColumn)
	} else if e.CaretLine < len(e.Lines)-1 {
		e.joinNext()
	}
	e.afterEdit()
}

func (e *MarkdownEditor) Indent(outdent bool) {
	if !outdent && e.openFoldedIdeaAbove(e.CaretLine) {
		return
	}
	source := e.Lines[e.CaretLine]
	if !plans.ListItemStartPattern.MatchString(source) {
		if !outdent {
			e.Insert("  ")
		}
		return
	}
	if outdent {
		removed := min(2, len(source)-len(strings.TrimLeft(source, " ")))
		e.Lines[e.CaretLine], e.CaretColumn = source[removed:], max(e.CaretColumn-removed, 0)
	} else {
		e.Lines[e.CaretLine], e.CaretColumn = "  "+source, e.CaretColumn+2
	}
	e.afterEdit()
}

func (e *MarkdownEditor) MoveHorizontally(step int, byWord bool) {
	e.GoalColumn = -1
	source := e.line()
	switch {
	case step < 0 && e.CaretColumn == 0 && e.nextShownLine(e.CaretLine, -1) >= 0:
		e.CaretLine = e.nextShownLine(e.CaretLine, -1)
		e.CaretColumn = runeCount(e.Lines[e.CaretLine])
	case step > 0 && e.CaretColumn == len(source) && e.nextShownLine(e.CaretLine, 1) >= 0:
		e.CaretLine, e.CaretColumn = e.nextShownLine(e.CaretLine, 1), 0
	case byWord && step < 0:
		before := []rune(strings.TrimRightFunc(string(source[:e.CaretColumn]), unicode.IsSpace))
		e.CaretColumn = lastSpace(before) + 1
	case byWord:
		at := e.CaretColumn
		for at < len(source) && unicode.IsSpace(source[at]) {
			at++
		}
		for at < len(source) && !unicode.IsSpace(source[at]) {
			at++
		}
		e.CaretColumn = at
	default:
		e.CaretColumn = min(max(e.CaretColumn+step, 0), len(source))
	}
}

// MoveVertically moves the caret a row up or down as drawn, keeping its column; false at the first or last row.
func (e *MarkdownEditor) MoveVertically(step, width int) bool {
	spans, row := e.caretLineRows(width)
	column := e.GoalColumn
	if column < 0 {
		column = e.caretScreenColumn(width)
	}
	switch {
	case 0 <= row+step && row+step < len(spans):
		e.PlaceCaret(e.CaretLine, row+step, column, width)
	case e.nextShownLine(e.CaretLine, step) >= 0:
		row := -1
		if step > 0 {
			row = 0
		}
		e.PlaceCaret(e.nextShownLine(e.CaretLine, step), row, column, width)
	default:
		return false
	}
	e.GoalColumn = column
	return true
}

func (e *MarkdownEditor) CaretToRowStartOrEnd(end bool, width int) {
	e.GoalColumn = -1
	spans, row := e.caretLineRows(width)
	switch {
	case !end:
		e.CaretColumn = spans[row][0]
	case row == len(spans)-1:
		e.CaretColumn = spans[row][1]
	default:
		e.CaretColumn = spans[row][1] - 1
	}
}

// Press handles an editing key; false for a key that isn't one, left to the rest of the pane.
func (e *MarkdownEditor) Press(key Key, width, page int) bool {
	switch {
	case e.pressFoldKey(key):
	case key.IsEnter():
		e.Enter()
	case key.Is("backspace", "ctrl+h"):
		e.Backspace()
	case key.Is("delete"):
		e.Delete()
	case key.Is("ctrl+w"):
		e.DeleteWord()
	case key.Is("ctrl+k"):
		e.KillLine()
	case key.Is("tab", "shift+tab"):
		e.Indent(key.Is("shift+tab"))
	case key.Is("left", "right"):
		e.MoveHorizontally(direction(key), false)
	case key.Is("ctrl+left", "alt+left", "alt+b"):
		e.MoveHorizontally(-1, true)
	case key.Is("ctrl+right", "alt+right", "alt+f"):
		e.MoveHorizontally(1, true)
	case key.Is("up", "down"):
		e.MoveVertically(direction(key), width)
	case key.Is("pgup", "pgdown"):
		step := 1
		if key.Is("pgup") {
			step = -1
		}
		for range max(page, 1) {
			if !e.MoveVertically(step, width) {
				break
			}
		}
	case key.Is("home", "end"):
		e.CaretToRowStartOrEnd(key.Is("end"), width)
	case key.Printable():
		e.Insert(key.Text)
	default:
		return false
	}
	return true
}

// enterIdea starts the next idea, or the next detail of one, after the caret.
func (e *MarkdownEditor) enterIdea() {
	source := e.line()
	column := e.CaretColumn
	detail := len(source) > 0 && unicode.IsSpace(source[0])
	lead := 0
	switch {
	case detail:
		lead = len(source) - len([]rune(strings.TrimLeftFunc(string(source), unicode.IsSpace)))
	case strings.HasPrefix(string(source), "- "):
		lead = 2
	}
	prefix := "- "
	if detail {
		prefix = string(source[:lead])
	}
	switch {
	case len(source) == 0:
		e.Lines = slices.Insert(e.Lines, e.CaretLine+1, "")
		e.CaretLine++
	case !detail && strings.TrimSpace(string(source[lead:])) == "":
		// An empty bullet stays one, rather than making another.
		return
	case column <= lead:
		e.Lines = slices.Insert(e.Lines, e.CaretLine, prefix)
		e.CaretLine++
	default:
		// On a folded idea the next one starts after its details, which stay its own.
		next := e.CaretLine + 1
		if block, ok := e.ideaAt(e.CaretLine); ok && e.isFolded(block) {
			next = detailsEnd(block)
		}
		before, after := strings.TrimRightFunc(string(source[:column]), unicode.IsSpace), prefix+strings.TrimLeftFunc(string(source[column:]), unicode.IsSpace)
		e.Lines = slices.Concat(e.Lines[:e.CaretLine], []string{before}, e.Lines[e.CaretLine+1:next], []string{after}, e.Lines[next:])
		e.CaretLine, e.CaretColumn = next, runeCount(prefix)
	}
	e.afterEdit()
}
