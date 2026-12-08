package ui

import (
	"fmt"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"pitwall/internal/agents"
	"pitwall/internal/plans"
	"pitwall/internal/state"
	"pitwall/internal/status"
)

var (
	changeReferencePattern = regexp.MustCompile(`^@(file|commit|uncommitted|repo) `)
	commandPrefixPattern   = regexp.MustCompile(`^/\S*$`)
	reviewPlacePattern     = regexp.MustCompile(`^(@(?:file|uncommitted|repo) [^\s:]+|@commit \S+(?: [^\s:]+:)?)(\S*) ?(.*)`)
)

// request is a request on its way to the agent, with how it is drawn: queued, or delivered and not yet acted on.
type request struct {
	text       string
	mark       string
	attr       Attr
	marginNote string
}

type tabSpan struct {
	start, end int
	tab        string
}

// frame is what the last drawing worked out, which the keys and clicks after it act on.
type frame struct {
	screen        *Screen
	cursorShown   bool
	numbered      bool
	numberedItems []string
	openQuestions []status.Question
	render        RenderedStatus
	body          []Row
	sources       []int
	shown         []ShownRow
	headerRows    int
	bodyHeight    int
	tabSpans      []tabSpan
	commands      []Command
	context       CommandContext
	selecting     bool
	queued        []string
	links         []shownLink
}

type shownLink struct {
	y, x, n int
	url     string
}

// tabBar is the top line: each tab, the current one bold and underlined, reversed while ↑ has moved
// the selection up to the tabs, with how many things wait in it; and where each tab is, for a click.
func tabBar(current string, waiting map[string]int, focused bool) (HeaderRow, []tabSpan) {
	segments := HeaderRow{{strings.Repeat(" ", LabelGutterWidth), 0}}
	column := LabelGutterWidth
	var spans []tabSpan
	for _, tab := range Tabs {
		if len(segments) > 1 {
			segments = append(segments, Segment{"   ", 0})
			column += 3
		}
		label := tab
		if waiting[tab] > 0 {
			label += " ·" + strconv.Itoa(waiting[tab])
		}
		attr := Dim
		if tab == current {
			attr = Bold | Underline
			if focused {
				attr = Reverse
			}
		}
		segments = append(segments, Segment{label, attr})
		spans = append(spans, tabSpan{column, column + DisplayWidth(label), tab})
		column += DisplayWidth(label)
	}
	return segments, spans
}

// reviewRows are the comments on the changes still on their way to the agent, under a Review
// heading, grouped by the file or commit they are on.
func reviewRows(requests []request, width int) []Row {
	type comment struct {
		text string
		request
	}
	var places []string
	byPlace := map[string][]comment{}
	for _, r := range requests {
		found := reviewPlacePattern.FindStringSubmatch(r.text)
		if found == nil {
			continue
		}
		place := strings.Replace(strings.TrimPrefix(found[1], "@"), "file ", "", 1)
		if _, seen := byPlace[place]; !seen {
			places = append(places, place)
		}
		byPlace[place] = append(byPlace[place], comment{strings.TrimSpace(found[2] + " " + found[3]), r})
	}
	if len(places) == 0 {
		return nil
	}
	rows := []Row{{}, {Text: "Review", Attr: Bold}}
	for _, place := range places {
		rows = append(rows, Row{Text: "  " + place})
		for _, c := range byPlace[place] {
			parts := Wrap(c.text, max(width-6, 10), "")
			if len(parts) == 0 {
				parts = []string{""}
			}
			for i, part := range parts {
				mark, note := c.mark, c.marginNote
				if i > 0 {
					mark, note = " ", ""
				}
				rows = append(rows, Row{Text: "    " + mark + " " + part, Attr: c.attr, MarginNote: note})
			}
		}
	}
	return rows
}

func readLines(path string) []string {
	text, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	return splitLines(string(text))
}

// chunks cuts text into pieces of width runes, with an empty one after text that fills its last.
func chunks(text string, width int) []string {
	runes := []rune(text)
	var found []string
	for i := 0; i <= len(runes); i += width {
		found = append(found, string(runes[i:min(i+width, len(runes))]))
	}
	return found
}

// render works out and draws the frame: the status read again, the rows, the boxes and the cursor.
func (m *Model) render() {
	m.agent.Read()
	if id := m.agent.SessionID(); id != m.sessionID() {
		m.openSession(state.StatusFile(id))
	}
	m.title = m.sessionTitle.Read()
	height, width := m.height, UsableWidth(m.width)
	agentName := m.agent.AgentName()
	f := frame{screen: NewScreen(m.width, m.height), numbered: strings.Contains(m.line.Draft, "@")}
	// While the input line contains @, the status stops updating so the @N labels don't move.
	m.readStatus(f.numbered)
	planFile := state.WithSuffix(m.path, ".plan")
	planUnderReview := fileExists(planFile)
	if !f.numbered {
		turnEnded := m.notifiedState == agents.StateBusy && m.agent.State() == agents.StateIdle
		for _, message := range NotificationsToSend(m.notifiedStatus, m.status, planUnderReview && !m.planWasUnderReview && m.notifiedStatus != nil, turnEnded, m.notifyLevel, agentName) {
			Notify(message, agentName)
			m.pendingBell = true
		}
		if m.status != nil {
			m.notifiedStatus = m.status
		}
		if s := m.agent.State(); s != "" {
			m.notifiedState = s
		}
	}
	m.planWasUnderReview = planUnderReview

	f.queued = readLines(m.line.Inbox)
	// Requests delivered to the agent stay shown until it rewrites the status after them.
	deliveredFile := state.WithSuffix(m.path, ".delivered")
	if info, err := os.Stat(deliveredFile); err == nil && !m.statusMtime.IsZero() && info.ModTime().Before(m.statusMtime) {
		os.Remove(deliveredFile)
	}
	// A ✓ in the right margin says the agent has the request, like a read receipt.
	var requests []request
	for _, text := range readLines(deliveredFile) {
		requests = append(requests, request{text, "▷", Pair(QueuedColor) | Dim, "✓"})
	}
	for _, text := range f.queued {
		requests = append(requests, request{text, "▶", Pair(QueuedColor), ""})
	}
	if m.status != nil {
		f.openQuestions = m.status.Questions()
	}
	requestLinesByItem := map[string][]RequestLine{}
	pickedOptions := map[string]PickedOption{}
	changeComments := 0
	for _, r := range requests {
		if changeReferencePattern.MatchString(r.text) {
			// A comment on the changes is drawn under the line it names, and only with the changes.
			changeComments++
			continue
		}
		if question, option, ok := OptionPickedBy(r.text, f.openQuestions); ok {
			pickedOptions[question] = PickedOption{option, r.mark, r.attr, r.marginNote}
			continue
		}
		for item, words := range CommentByItem(r.text) {
			requestLinesByItem[item] = append(requestLinesByItem[item], RequestLine{r.mark + " " + words, r.attr, r.marginNote})
		}
	}

	tab := m.tab
	f.selecting = m.selectingIn[tab]
	// In the status view, an @N in the line being typed selects its item.
	if reference := referencePattern.FindStringSubmatch(m.line.Draft); f.selecting && reference != nil {
		if n, _ := strconv.Atoi(reference[1]); n > 0 && n <= len(m.frame.numberedItems) {
			m.selectedKey = m.frame.numberedItems[n-1]
		}
	}
	if m.status != nil {
		options := StatusRenderOptions{
			Width: width - LabelGutterWidth, Numbered: f.numbered, RequestLinesByItem: requestLinesByItem, OpenedFolds: m.openedFolds,
			Durations: m.stepTimes.Durations(*m.status, time.Now()), PickedOptions: pickedOptions,
		}
		if f.selecting && !m.tabsFocused {
			options.Selected = m.selectedKey
		}
		f.render = RenderStatus(*m.status, options)
		if selectable := f.render.Selectable; f.selecting && len(selectable) > 0 && !slices.Contains(selectable, m.selectedKey) {
			// An item gone from the status gives way to its question, if it was an option, or to the current step.
			question, _, _ := strings.Cut(m.selectedKey, " › ")
			current := ""
			if steps := m.status.CurrentSteps(); len(steps) > 0 {
				current = steps[0].Text
			}
			switch {
			case slices.Contains(selectable, question):
				m.selectedKey = question
			case current != "" && slices.Contains(selectable, current):
				m.selectedKey = current
			default:
				m.selectedKey = selectable[0]
			}
			options.Selected = m.selectedKey
			f.render = RenderStatus(*m.status, options)
		}
	}
	f.numberedItems = f.render.NumberedItems
	body := Wrapped(f.render.Rows, width-LabelGutterWidth, &f.sources)
	if m.reviewInStatus {
		extra := reviewRows(requests, width-LabelGutterWidth)
		body = append(body, extra...)
		f.sources = append(f.sources, slices.Repeat([]int{-1}, len(extra))...)
	}
	// The comment being typed goes under the selected line, in place of the placeholder left there.
	draftAt := slices.IndexFunc(body, func(row Row) bool { return row.Label == CommentDraftLabel })
	// A command is no comment on a line, so it is typed in the input line at the bottom.
	typingInline := draftAt >= 0 && !strings.HasPrefix(m.line.Draft, "/")
	var commentRows []Row
	cursorRow, cursorX, draftWidth := -1, 0, 1
	if draftAt >= 0 {
		draftIndent := len(body[draftAt].MarginNote)
		draftWidth = max(width-LabelGutterWidth-1-draftIndent-MarkWidth, 1)
		if m.line.Draft != "" && typingInline {
			for i, part := range chunks(m.line.Draft, draftWidth) {
				mark := "❯"
				if i > 0 {
					mark = " "
				}
				commentRows = append(commentRows, Row{Text: strings.Repeat(" ", draftIndent) + mark + " " + part, Attr: Pair(QueuedColor)})
			}
		}
		body = slices.Concat(body[:draftAt], commentRows, body[draftAt+1:])
		f.sources = slices.Concat(f.sources[:draftAt], slices.Repeat(f.sources[draftAt:draftAt+1], len(commentRows)), f.sources[draftAt+1:])
		cursorRow, cursorX = draftAt-1, LabelGutterWidth+draftIndent-2
		if len(commentRows) > 0 {
			runes := []rune(m.line.Draft)
			lineStart := m.line.Cursor / draftWidth * draftWidth
			cursorRow, cursorX = draftAt, LabelGutterWidth+draftIndent+MarkWidth+DisplayWidth(string(runes[lineStart:m.line.Cursor]))
		}
	}
	m.line.ShortQuotes = map[string]string{}

	// A request naming no item shown goes under the text, above the input line.
	shownItems := map[string]bool{}
	for _, item := range f.numberedItems {
		shownItems[item] = true
	}
	planLines := m.planLineTexts()
	var unplaced []request
	for _, r := range requests {
		if changeReferencePattern.MatchString(r.text) {
			continue
		}
		namesShown, namesPlanLine := false, false
		for item := range CommentByItem(r.text) {
			namesShown = namesShown || shownItems[item]
			namesPlanLine = namesPlanLine || planLines[item]
		}
		if !namesShown && !namesPlanLine {
			unplaced = append(unplaced, request{WithoutExpansions(r.text, shownItems), r.mark, r.attr, r.marginNote})
		}
	}
	rowWidth := width - 3
	draftRows := chunks(m.line.Draft, rowWidth)
	var bottom []BottomRow
	for _, r := range unplaced {
		runes := []rune(r.text)
		for i := 0; i < len(runes); i += rowWidth {
			mark, note := r.mark, r.marginNote
			if i > 0 {
				mark, note = " ", ""
			}
			bottom = append(bottom, BottomRow{mark + " " + string(runes[i:min(i+rowWidth, len(runes))]), r.attr, note})
		}
	}
	if len(bottom) > 0 {
		bottom = slices.Insert(bottom, 0, BottomRow{strings.Repeat("┄", width-1), Dim, ""})
	}
	rule := BottomRow{strings.Repeat("─", width-1), Dim, ""}
	bottom = append(bottom, rule)
	if !typingInline {
		bottom = append(bottom, BottomRow{"❯ " + draftRows[0], 0, ""})
		for _, row := range draftRows[1:] {
			bottom = append(bottom, BottomRow{"  " + row, 0, ""})
		}
		bottom = append(bottom, rule)
	}

	// A turn that ended with no tool call to stop after is paused all the same.
	if m.agent.State() == agents.StateIdle && fileExists(m.pauseFile()) {
		os.Rename(m.pauseFile(), state.WithSuffix(m.path, ".paused"))
	}
	pauseState := m.pauseState()
	waitingIn := map[string]int{"Status": len(f.openQuestions), "Changes": changeComments}
	if planUnderReview {
		if text, err := os.ReadFile(planFile); err == nil {
			waitingIn["Plan"] = plans.OpenQuestionCount(string(text))
		}
	}
	tabs, spans := tabBar(tab, waitingIn, m.tabsFocused)
	f.tabSpans = spans
	// The divider closes the tabs even with nothing beside them.
	headerRows := []HeaderRow{append(tabs, Segment{tabDivider, Dim})}
	headerRows = append(headerRows, PauseRows(pauseState, width-1)[:min(len(PauseRows(pauseState, width-1)), 1)]...)
	headerRows = append(headerRows, HeaderRow{{strings.Repeat("─", width-1), Dim}})
	f.headerRows = len(headerRows)
	f.bodyHeight = height - len(bottom) - 1 - len(headerRows)
	m.scroll = max(0, min(m.scroll, ScrollLimit(body, f.bodyHeight)))
	if draftAt >= 0 && m.scrollToSelection {
		m.scroll = ScrollToShow(body, draftAt-1, draftAt-1+len(commentRows), m.scroll, f.bodyHeight)
		if m.centredScrolling {
			m.scroll = max(ScrollToCentre(body, draftAt-1, m.scroll, f.bodyHeight), ScrollToShow(body, draftAt-1, draftAt-1+len(commentRows), 0, f.bodyHeight))
		}
	}
	m.scrollToSelection = false

	footer := "waiting for " + m.path
	if !m.statusMtime.IsZero() {
		footer = "updated " + FormatAge(time.Since(m.statusMtime).Seconds()) + " ago"
	}
	if words, ok := agents.StateWords[m.agent.State()]; ok {
		footer += " · " + agentName + " is " + words
	}
	if len(f.queued) > 0 {
		footer += fmt.Sprintf(" · %d not yet seen by %s", len(f.queued), agentName)
	}
	f.context = CommandContext{
		PlanUnderReview: planUnderReview, Selecting: f.selecting, CentredScrolling: m.centredScrolling, Queued: len(f.queued) > 0,
		PauseState: pauseState, NotifyLevel: m.notifyLevel, AgentName: agentName,
	}
	if commandPrefixPattern.MatchString(m.line.Draft) {
		for _, command := range SlashCommands(f.context) {
			if strings.HasPrefix(command.Name, m.line.Draft) {
				f.commands = append(f.commands, command)
			}
		}
	}
	m.commandChoice = min(m.commandChoice, max(len(f.commands)-1, 0))
	if !m.answerBoxHidden {
		m.answerBox = AnswerBoxAtCursor(m.line, f.numberedItems, f.openQuestions, m.answerBox)
	}
	switch {
	case len(f.commands) > 0:
		footer = "↑↓ choose · Tab completes · Enter runs"
	case m.answerBox != nil:
		footer = "Enter sends · Esc hides"
		if len(m.answerBox.Options) > 0 {
			footer = "↑↓ choose an answer · " + footer
		}
	case f.numbered && !m.statusMtime.IsZero():
		footer += " · not updating while the input has @"
	case m.status != nil:
		// At most four keys, those that do something here and now; / lists the rest.
		var keys []string
		switch {
		case m.tabsFocused:
			keys = []string{"←→ tab", "↓ back to the tab"}
		case f.selecting:
			keys = []string{"↑↓ pick", "type to comment", "←→ fold", "Esc stops"}
		default:
			if len(f.openQuestions) > 0 {
				keys = append(keys, "Tab answers")
			}
			keys = append(keys, "@N names an item", "Ctrl+R select", "Ctrl+T next tab")
		}
		footer += " · " + strings.Join(append(keys[:min(len(keys), 4)], "/ more"), " · ")
	}
	bottom = append(bottom, BottomRow{"  " + strings.TrimPrefix(footer, " · "), Dim, ""})

	screen := f.screen
	var pieces []LinkPiece
	f.shown = Draw(screen, body, bottom, m.scroll, headerRows, DrawOptions{LinkPieces: &pieces})
	f.body = body
	if m.answerBox != nil {
		DrawBox(screen, m.answerBox.Rows(width-1), height-len(bottom))
	}
	if m.textBox != nil {
		DrawBox(screen, m.textBox.Rows(width-1), height-len(bottom))
	}
	if len(f.commands) > 0 {
		// On a short pane the menu shows as many commands as fit, scrolled to the one chosen.
		menuHeight := min(len(f.commands), max(height-len(bottom)-len(headerRows), 1))
		menuScroll := min(max(m.commandChoice-menuHeight+1, 0), len(f.commands)-menuHeight)
		top := max(height-len(bottom)-menuHeight, 0)
		for i, row := range CommandRows(f.commands, m.commandChoice, width-1)[menuScroll : menuScroll+menuHeight] {
			screen.AddStr(top+i, 0, row.Text, row.Attr)
		}
	}
	// The selected line shows where a comment goes; the cursor shows only once one is typed.
	f.cursorShown = !(typingInline && len(commentRows) == 0)
	switch {
	case !typingInline:
		runes := []rune(m.line.Draft)
		row := m.line.Cursor / rowWidth
		screen.Move(height-2-len(draftRows)+row, 2+DisplayWidth(string(runes[row*rowWidth:m.line.Cursor])))
	default:
		y := slices.IndexFunc(f.shown, func(row ShownRow) bool { return row.Index == cursorRow })
		if y < 0 {
			f.cursorShown = false
		} else {
			screen.Move(len(headerRows)+y+m.line.Cursor/draftWidth*min(len(commentRows), 1), cursorX)
		}
	}
	f.links = showLinks(screen, pieces, height-len(bottom))
	m.frame = f
}

// showLinks makes links of the parts of pieces the screen's first rows still show, since a box may
// be drawn over them, and of any other URL shown there, such as one in a box; each underlined.
func showLinks(screen *Screen, pieces []LinkPiece, rows int) []shownLink {
	var shown []shownLink
	covered := map[[2]int]bool{}
	add := func(y, x, n int, url string) {
		shown = append(shown, shownLink{y, x, n, url})
		for column := x; column < x+n; column++ {
			covered[[2]int{y, column}] = true
		}
	}
	for _, piece := range pieces {
		if piece.Y >= rows {
			continue
		}
		start := -1
		column := piece.X
		for _, grapheme := range append(graphemes(piece.Text), "") {
			same := grapheme != "" && screen.ContentAt(piece.Y, column) == grapheme
			if same && start < 0 {
				start = column
			} else if !same && start >= 0 {
				add(piece.Y, start, column-start, piece.URL)
				start = -1
			}
			column += DisplayWidth(grapheme)
		}
	}
	for y := range rows {
		text := []rune(screen.Text(y))
		for _, link := range URLsIn(string(text)) {
			x, n := DisplayWidth(string(text[:link.Start])), DisplayWidth(string(text[link.Start:link.End]))
			if !slices.ContainsFunc(shown, func(s shownLink) bool { return s.y == y && s.x < x+n && x < s.x+s.n }) && !covered[[2]int{y, x}] {
				add(y, x, n, link.URL)
			}
		}
	}
	for _, link := range shown {
		for x := link.x; x < link.x+link.n; x++ {
			screen.SetAttr(link.y, x, 1, screen.AttrAt(link.y, x)|Underline)
		}
		screen.SetLink(link.y, link.x, link.n, link.url)
	}
	return shown
}

// planLineTexts are the lines of the plan the Plan tab would show, and their short quotes: a request
// naming one is a comment on the plan, which the status leaves out.
func (m *Model) planLineTexts() map[string]bool {
	texts := map[string]bool{}
	files := plans.SessionPlanFiles(m.path)
	if len(files) == 0 {
		return texts
	}
	source, err := os.ReadFile(files[0])
	if err != nil {
		return texts
	}
	for _, line := range plans.Lines(string(source), true) {
		text := strings.TrimSpace(line.Text)
		texts[text], texts[plans.ShortQuote(text)] = true, true
	}
	return texts
}
