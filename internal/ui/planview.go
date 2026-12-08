package ui

import (
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"pitwall/internal/changes"
	"pitwall/internal/plans"
	"pitwall/internal/rounds"
)

type PlanRenderOptions struct {
	Numbered           bool
	RequestLinesByItem map[string][]RequestLine
	Selected           int
	// Lines highlighted like the selected one: those an @N in the line being typed names.
	Mentioned      []int
	FoldedSections map[string]bool
	// Headings below the top level drawn in regular weight, two columns in, under their top heading.
	PlainSubheadings bool
	// The text is a diff document of the Changes tab: laid out line by line, without joining a
	// paragraph's lines, and its removed and added lines in red and green, the words that changed
	// in a pair standing out.
	IsDiff bool
	// The columns the rows are wrapped to, which a table is laid out to fit; 0 draws a table at its full width.
	Width int
	// ChangeMarks, if set, are the lines of a plan changed since the version the user last read, marked in it.
	ChangeMarks *ChangeMarks
}

// ChangeMarks are the lines of a plan changed since the version the user last read: each changed or
// added line has a bar in the margin, the words that changed in a changed one stand out, and the lines
// removed show as one dim line where they were.
type ChangeMarks struct {
	// The text each changed line had, by its text now.
	ChangedFrom map[string]string
	Added       map[string]bool
	// How many lines were removed after each line, by its text; "" for those before the first.
	RemovedAfter map[string]int
}

// changeMarksOf are the change marks for the lines a comparison found changed.
func changeMarksOf(comparison rounds.Comparison) *ChangeMarks {
	changeMarks := &ChangeMarks{map[string]string{}, map[string]bool{}, map[string]int{}}
	for _, change := range comparison.Changes {
		switch change.Kind {
		case rounds.Changed:
			changeMarks.ChangedFrom[change.New] = change.Old
		case rounds.Added:
			changeMarks.Added[change.New] = true
		case rounds.Removed:
			changeMarks.RemovedAfter[change.AfterLine]++
		}
	}
	return changeMarks
}

// removedRow is the dim line that stands for count lines removed.
func removedRow(count int, indent string) Row {
	noun := "line"
	if count > 1 {
		noun = "lines"
	}
	return Row{Text: indent + "‹ " + strconv.Itoa(count) + " " + noun + " removed ›", Attr: Dim}
}

// withChangedWords is shown, a line's text as drawn, with the words where it differs from the
// line's old text marked; source is the line's text, and old its old text, both as the plan has them.
func withChangedWords(shown, source, old string, inCode bool) string {
	oldShown, _ := plans.StyleLine(old, inCode)
	newShown, _ := plans.StyleLine(source, inCode)
	_, spans, ok := plans.ChangedSpans(oldShown, newShown)
	if !ok {
		return shown
	}
	// What shown has before the line's own text: the indent of a nested item.
	return withSpansMarked(shown, spans, utf8.RuneCountInString(shown)-utf8.RuneCountInString(newShown))
}

// withSpansMarked is text with each span, lead characters on, marked to stand out when drawn.
func withSpansMarked(text string, spans []plans.Span, lead int) string {
	runes := []rune(text)
	for _, span := range slices.Backward(spans) {
		start, end := lead+span.Start, lead+span.End
		if start < 0 || end > len(runes) {
			return text
		}
		runes = slices.Concat(runes[:start], []rune(ChangedSpanStart), runes[start:end], []rune(ChangedSpanEnd), runes[end:])
	}
	return string(runes)
}

type RenderedPlan struct {
	Rows []Row
	// The numbered items given, with the plan's lines that can be selected after them.
	NumberedItems []string
	// The text of each line that can be selected.
	SelectableLines []string
	// For each selectable line, the index of the heading whose section it is in, -1 before the first heading.
	HeadingOf []int
	// The selected line's index, kept within the selectable lines.
	Selected int
	// The index in Rows of each selectable line's row.
	SelectableLineRows []int
}

func styleAttr(style plans.Style) Attr {
	var attr Attr
	if style&plans.Bold != 0 {
		attr |= Bold
	}
	if style&plans.Underline != 0 {
		attr |= Underline
	}
	if style&plans.Dim != 0 {
		attr |= Dim
	}
	return attr
}

func leadingSpaces(text string) int {
	runes := []rune(text)
	return len(runes) - len([]rune(strings.TrimLeftFunc(text, unicode.IsSpace)))
}

// RenderPlan is a plan, a draft or a diff document as rows. The pending requests about a line are drawn under it, and after
// them, under the selected line, a placeholder labelled CommentDraftLabel for the comment being typed.
// A heading in FoldedSections hides its section, up to the next heading of its level or above.
func RenderPlan(text string, numberedItems []string, options PlanRenderOptions) RenderedPlan {
	type visibleLine struct {
		plans.Line
		isHeading bool
	}
	var visible []visibleLine
	var lines []plans.Line
	foldedLevel := 0
	// The changes' documents are laid out line by line, so only a plan's lines are joined.
	for _, line := range plans.Lines(text, !options.IsDiff) {
		var heading []string
		if !line.InCode {
			heading = plans.HeadingPattern.FindStringSubmatch(line.Text)
		}
		if foldedLevel > 0 && !(heading != nil && len(heading[1]) <= foldedLevel) {
			continue
		}
		foldedLevel = 0
		if heading != nil && options.FoldedSections[strings.TrimSpace(line.Text)] {
			foldedLevel = len(heading[1])
		}
		visible = append(visible, visibleLine{line, heading != nil})
		lines = append(lines, line)
	}
	nonBlank := 0
	texts := make([]string, len(visible))
	for i, line := range visible {
		texts[i] = line.Text
		if strings.TrimSpace(line.Text) != "" {
			nonBlank++
		}
	}
	// A table is a header row, its delimiter and the rows after them.
	tables := map[int]*tableGrid{}
	isTableRow := func(i int) bool { return i < len(visible) && !visible[i].InCode && plans.IsTableRow(visible[i].Text) }
	for start := 0; start < len(visible); start++ {
		if !isTableRow(start) || !isTableRow(start+1) || !plans.IsTableDelimiterRow(visible[start+1].Text) {
			continue
		}
		end := start + 2
		for isTableRow(end) {
			end++
		}
		if grid := newTableGrid(texts, start, end, options.Width); grid != nil {
			for index := start; index < end; index++ {
				tables[index] = grid
			}
		}
		start = end - 1
	}
	render := RenderedPlan{NumberedItems: numberedItems, Selected: min(options.Selected, max(nonBlank-1, 0))}
	var spans map[int][]plans.Span
	if options.IsDiff {
		spans = plans.ChangedSpansByLine(lines)
	}
	currentHeading := -1
	if options.ChangeMarks != nil && options.ChangeMarks.RemovedAfter[""] > 0 {
		render.Rows = append(render.Rows, removedRow(options.ChangeMarks.RemovedAfter[""], ""))
	}
	for index, line := range visible {
		source := line.Text
		if strings.TrimSpace(source) == "" {
			if last := len(render.Rows) - 1; last >= 0 && (render.Rows[last].Text != "" || render.Rows[last].Label == CommentDraftLabel) {
				render.Rows = append(render.Rows, Row{})
			}
			continue
		}
		grid := tables[index]
		if grid != nil && index == grid.start {
			render.Rows = append(render.Rows, grid.border("┌", "┬", "┐"))
		}
		if grid != nil && index == grid.delimiterRow {
			if index == grid.end-1 {
				render.Rows = append(render.Rows, grid.border("└", "┴", "┘"))
			} else {
				render.Rows = append(render.Rows, grid.border("├", "┼", "┤"))
			}
			continue
		}
		if grid != nil && index > grid.delimiterRow+1 {
			render.Rows = append(render.Rows, grid.border("├", "┼", "┤"))
		}
		shown, style := plans.StyleLine(source, line.InCode)
		var tableLines []string
		if grid != nil {
			tableLines = grid.rowLines(source)
			shown, style = tableLines[0], 0
			if index == grid.start {
				style = plans.Bold
			}
		}
		attr := styleAttr(style)
		if kind := strings.TrimLeft(source, "​"); options.IsDiff && line.InCode && (strings.HasPrefix(kind, "+") || strings.HasPrefix(kind, "-")) {
			// Green or red, every row it wraps onto too; dimmed where it has a pair, so the words
			// that changed stand out.
			attr = Pair(ContradictedColor)
			if strings.HasPrefix(kind, "+") {
				attr = Pair(AddedColor)
			}
			lineSpans, paired := spans[index]
			if paired {
				attr |= Dim
			}
			runes := []rune(shown)
			for _, span := range slices.Backward(lineSpans) {
				start, end := 2+span.Start, 2+span.End
				runes = slices.Concat(runes[:start], []rune(ChangedSpanStart), runes[start:end], []rune(ChangedSpanEnd), runes[end:])
			}
			shown = string(runes)
		}
		if options.PlainSubheadings && line.isHeading && !strings.HasPrefix(source, "# ") {
			shown, attr = "  "+shown, 0
		}
		item := strings.TrimSpace(source)
		changeBar := false
		if options.ChangeMarks != nil {
			old, changed := options.ChangeMarks.ChangedFrom[item]
			changeBar = changed || options.ChangeMarks.Added[item]
			if changed && grid == nil {
				shown = withChangedWords(shown, item, old, line.InCode)
			}
		}
		render.NumberedItems = append(render.NumberedItems, item)
		indent := strings.Repeat(" ", leadingSpaces(shown)+2)
		if len(render.SelectableLines) == render.Selected || slices.Contains(options.Mentioned, len(render.SelectableLines)) {
			attr |= Reverse
		}
		folded := line.isHeading && options.FoldedSections[item]
		render.SelectableLineRows = append(render.SelectableLineRows, len(render.Rows))
		row := Row{Text: shown, Attr: attr, PrewrappedRows: tableLines, ChangeBar: changeBar}
		if options.Numbered {
			row.Label = "@" + strconv.Itoa(len(render.NumberedItems))
		}
		if folded {
			row.MarginNote = "▶"
		}
		if !line.InCode && plans.CommitGraphRowPattern.MatchString(source) {
			hanging := "  " + changes.GraphContinuation(source)
			row.HangingIndent = &hanging
		}
		render.Rows = append(render.Rows, row)
		requests := options.RequestLinesByItem[item]
		if len(requests) == 0 {
			requests = options.RequestLinesByItem[plans.ShortQuote(item)]
		}
		for _, request := range requests {
			render.Rows = append(render.Rows, Row{Text: indent + request.Text, Attr: request.Attr, MarginNote: request.MarginNote})
		}
		if len(render.SelectableLines) == render.Selected {
			// Its margin note carries the indent the comment is typed at.
			render.Rows = append(render.Rows, Row{Label: CommentDraftLabel, MarginNote: indent})
		}
		if options.ChangeMarks != nil && options.ChangeMarks.RemovedAfter[item] > 0 {
			render.Rows = append(render.Rows, removedRow(options.ChangeMarks.RemovedAfter[item], strings.Repeat(" ", leadingSpaces(shown))))
		}
		if folded {
			render.Rows = append(render.Rows, Row{})
		}
		if grid != nil && index == grid.end-1 {
			render.Rows = append(render.Rows, grid.border("└", "┴", "┘"))
		}
		if line.isHeading {
			currentHeading = len(render.SelectableLines)
		}
		render.HeadingOf = append(render.HeadingOf, currentHeading)
		render.SelectableLines = append(render.SelectableLines, item)
	}
	return render
}

// planHeaderRows are the line above the plan, if it has anything to say: first leadingParts, then
// how many of the plan's Open questions are unanswered, how many comments on its lines the agent
// hasn't answered yet, and how to approve it; on a second row what doesn't fit width on the first,
// cut where that doesn't fit either.
func planHeaderRows(planText string, underReview bool, requests []request, planItems []string, leadingParts []string, width int) []HeaderRow {
	counted := func(count int, noun string) []string {
		switch {
		case count == 0:
			return nil
		case count > 1:
			noun += "s"
		}
		return []string{strconv.Itoa(count) + " " + noun}
	}
	unanswered := 0
	if underReview {
		unanswered = plans.OpenQuestionCount(planText)
	}
	comments := 0
	for _, r := range requests {
		for item := range CommentByItem(r.text) {
			if slices.Contains(planItems, item) {
				comments++
				break
			}
		}
	}
	parts := slices.Concat(leadingParts, counted(unanswered, "unanswered question"), counted(comments, "open comment"))
	if underReview {
		parts = append(parts, "Ctrl+A to approve")
	}
	if len(parts) == 0 {
		return nil
	}
	indent := strings.Repeat(" ", LabelGutterWidth)
	rows := []HeaderRow{{{indent + parts[0], Bold}}}
	for _, part := range parts[1:] {
		last := &rows[len(rows)-1][0]
		if DisplayWidth(last.Text+" · "+part) > width && len(rows) < 2 {
			rows = append(rows, HeaderRow{{indent + part, Bold}})
		} else {
			last.Text += " · " + part
		}
	}
	return rows
}
