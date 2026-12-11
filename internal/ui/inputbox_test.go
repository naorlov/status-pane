package ui

import (
	"slices"
	"strings"
	"testing"

	"pitwall/internal/state"
)

func TestADraftWrapsBetweenWordsNotMidWord(t *testing.T) {
	var rows []string
	draft := []rune("the box wraps between words")
	for _, span := range DraftRows(draft, 12) {
		rows = append(rows, string(draft[span[0]:span[1]]))
	}
	if want := []string{"the box ", "wraps ", "between ", "words"}; !slices.Equal(rows, want) {
		t.Fatalf("the rows are %q, not %q", rows, want)
	}
}

func TestAWordWiderThanARowIsCutAndANewlineEndsARow(t *testing.T) {
	var rows []string
	draft := []rune("abcdefghij\n\nend")
	for _, span := range DraftRows(draft, 4) {
		rows = append(rows, string(draft[span[0]:span[1]]))
	}
	if want := []string{"abcd", "efgh", "ij", "", "end"}; !slices.Equal(rows, want) {
		t.Fatalf("the rows are %q, not %q", rows, want)
	}
}

func TestInputBoxRowsFillThePaneWidthForEveryTitleAndDraft(t *testing.T) {
	boxes := []InputBox{
		{Title: "Claude", Glyph: "❯", Placeholder: "request · / command · @N a line"},
		{Title: "Claude", Glyph: "❯", Hints: "⇧⏎ new line · ⏎ send"},
		{Title: "Command", Hints: "Tab completes · ⏎ runs"},
		{Title: "Answer: Pick one: a question long enough to be cut short in the title", Glyph: "?", Hints: "⏎ send · Esc hides"},
		{Title: "Comment on parser.py:3-7", Glyph: "@", Hints: "⇧⏎ new line · ⏎ send"},
	}
	drafts := []string{"", "one row", strings.Repeat("a row of words ", 20), strings.Repeat("line\n", 12) + "last"}
	for _, width := range []int{20, 39, 40, 56, 120} {
		for _, box := range boxes {
			for _, draft := range drafts {
				rows, _, _ := InputBoxRows(box, draft, len([]rune(draft)), width, 6)
				for i, row := range rows {
					border := i == 0 || i == len(rows)-1
					if got := DisplayWidth(row.Text); border && got != width || !border && box.hasSides(width) && got != width || got > width {
						t.Fatalf("%q at width %d with draft %q: row %d is %d wide:\n%s", box.Title, width, draft, i, got, row.Text)
					}
				}
			}
		}
	}
}

// tallPane is a pane high enough for a box of several rows.
func tallPane(t *testing.T) *testPane {
	p := paneWithThirtySteps(t)
	p.Resize(testWidth, 3*testHeight)
	return p
}

// boxRows are the rows of the input box at the bottom, its draft's rows without the sides.
func (p *testPane) boxRows() []string {
	p.t.Helper()
	var rows []string
	first := inputBoxRow(p.Rows())
	if first < 0 {
		p.t.Fatalf("no input box on the screen:\n%s", p.Text())
	}
	for _, row := range p.Rows()[first:] {
		if !strings.HasPrefix(row, "│") {
			break
		}
		rows = append(rows, strings.TrimSpace(strings.Trim(row, "│")))
	}
	return rows
}

func TestShiftEnterAndAltEnterStartANewLineAndTheRequestIsSentWithItsLines(t *testing.T) {
	p := tallPane(t)
	p.Type("first line of a request that is long enough to wrap between words")
	p.Press("S-Enter")
	p.Type("second")
	p.Press("M-Enter")
	p.Type("third")
	if rows, want := p.boxRows(), []string{"❯ first line of a request that is long enough to", "wrap between words", "second", "third"}; !slices.Equal(rows, want) {
		t.Fatalf("the box holds %q, not %q", rows, want)
	}
	p.Press("Enter")
	// The inbox holds a request a line: its later lines go indented.
	p.inboxIs("first line of a request that is long enough to wrap between words\n  second\n  third\n")
	if queued := state.TakeInbox(p.StatusFile()); queued != "first line of a request that is long enough to wrap between words\n  second\n  third" {
		t.Fatalf("the agent is handed %q", queued)
	}
}

func TestARequestOfSeveralLinesComesBackWholeFromTheInboxAndTheHistory(t *testing.T) {
	p := tallPane(t)
	p.Type("one")
	p.Press("S-Enter")
	p.Type("two")
	p.Press("Enter")
	p.WaitFor(contains("▶ one", "  two"))
	p.Press("Up")
	if rows := p.boxRows(); !slices.Equal(rows, []string{"❯ one", "two"}) {
		t.Fatalf("taken back, the box holds %q", rows)
	}
	if exists(p.SessionFile(".inbox")) && p.Read(p.SessionFile(".inbox")) != "" {
		t.Fatalf("the inbox still holds %q", p.Read(p.SessionFile(".inbox")))
	}
	p.Press("Enter")
	state.TakeInbox(p.StatusFile())
	p.Press("C-Up")
	if rows := p.boxRows(); !slices.Equal(rows, []string{"❯ one", "two"}) {
		t.Fatalf("from the history, the box holds %q", rows)
	}
}

func TestUpAndDownMoveBetweenTheRowsOfADraftAndWalkTheHistoryFromItsFirstAndLast(t *testing.T) {
	p := tallPane(t)
	p.Type("earlier")
	p.Press("Enter")
	state.TakeInbox(p.StatusFile())
	p.Type("abc")
	p.Press("S-Enter")
	p.Type("defgh")
	_, last := p.Cursor()
	p.Press("Up")
	if x, y := p.Cursor(); y != last-1 || x != DisplayWidth("│ ❯ abc") {
		t.Fatalf("up moved the cursor to %d, %d", x, y)
	}
	p.Press("Down")
	if x, y := p.Cursor(); y != last || x != DisplayWidth("│   def") {
		t.Fatalf("down moved the cursor to %d, %d", x, y)
	}
	p.Press("Up", "Up")
	if line := p.InputLine(); line != "❯ earlier" {
		t.Fatalf("up from the first row put %q on the line", line)
	}
}

func TestHomeEndAndAltArrowsMoveByRowAndByWord(t *testing.T) {
	p := tallPane(t)
	p.Type("one two")
	p.Press("S-Enter")
	p.Type("three four")
	_, y := p.Cursor()
	cursorAt := func(want string) {
		t.Helper()
		if x, at := p.Cursor(); x != DisplayWidth(want) || at != y {
			t.Fatalf("the cursor is at %d, %d, not after %q on row %d", x, at, want, y)
		}
	}
	p.Press("Home")
	cursorAt("│   ")
	p.Press("End")
	cursorAt("│   three four")
	p.Press("M-Left")
	cursorAt("│   three ")
	p.Press("M-Left")
	cursorAt("│   ")
	p.Press("M-Right")
	cursorAt("│   three")
}

func TestTheBoxGrowsToAThirdOfThePaneThenScrollsToKeepTheCursorInSight(t *testing.T) {
	p := paneWithThirtySteps(t)
	for i := range 12 {
		if i > 0 {
			p.Press("S-Enter")
		}
		p.Type("line " + string(rune('a'+i)))
	}
	rows := p.Rows()
	top := inputBoxRow(rows) - 1
	if !strings.Contains(rows[top], "↑ ") || !strings.Contains(rows[top], " more ─╮") {
		t.Fatalf("the top border doesn't say there is more above:\n%s", strings.Join(rows, "\n"))
	}
	if shown := p.boxRows(); len(shown)+2 > len(rows)/3+1 || shown[len(shown)-1] != "line l" {
		t.Fatalf("the box shows %q on a pane %d rows high", shown, len(rows))
	}
	p.Press("Up", "Up", "Up", "Up", "Up", "Up", "Up", "Up", "Up", "Up", "Up")
	rows = p.Rows()
	if shown := p.boxRows(); shown[0] != "❯ line a" || !strings.Contains(rows[inputBoxRow(rows)+len(shown)], "↓ ") {
		t.Fatalf("at the first row, the box shows %q:\n%s", shown, strings.Join(rows, "\n"))
	}
}

func TestALongPasteGoesInAsAChipThatBackspaceRemovesWholeAndIsSentInFull(t *testing.T) {
	p := paneWithThirtySteps(t)
	pasted := strings.Repeat("a pasted line\n", 7)
	p.Type("see ")
	p.Paste(pasted)
	if line := p.InputLine(); line != "❯ see [Pasted text #1 +7 lines]" {
		t.Fatalf("the line is %q", line)
	}
	p.Press("BSpace")
	if line := p.InputLine(); line != "❯ see" {
		t.Fatalf("Backspace left %q", line)
	}
	p.Paste(pasted)
	p.Press("Enter")
	p.inboxIs("see " + strings.ReplaceAll(strings.TrimSuffix(pasted, "\n"), "\n", "\n  ") + "\n")

	p.Type("then")
	p.Paste(pasted)
	if line := p.InputLine(); line != "❯ then [Pasted text #3 +7 lines]" {
		t.Fatalf("a chip after a word is not set apart by a space: %q", line)
	}
}

func TestAQueuedRequestShowsItsLongPasteAsItsChip(t *testing.T) {
	p := paneWithThirtySteps(t)
	p.Type("see ")
	p.Paste(strings.Repeat("a pasted line\n", 7))
	p.Press("Enter")
	rows := strings.Join(p.Rows(), "\n")
	if !strings.Contains(rows, "see [Pasted text #1 +7 lines]") || strings.Contains(rows, "a pasted line") {
		t.Fatalf("the queued request doesn't show the paste as its chip:\n%s", rows)
	}
}

func TestAShortPasteKeepsItsLines(t *testing.T) {
	p := paneWithThirtySteps(t)
	p.Paste("one\ntwo\n")
	if rows := p.boxRows(); !slices.Equal(rows, []string{"❯ one", "two"}) {
		t.Fatalf("the box holds %q", rows)
	}
}

func TestTheBoxIsTitledWithWhereEnterSendsAndItsGlyphShowsTheKindOfText(t *testing.T) {
	p := paneWithOptions(t).Open()
	titled := func(title, row string) {
		t.Helper()
		rows := p.Rows()
		at := slices.IndexFunc(rows, func(r string) bool { return strings.HasPrefix(r, "╭─ "+title+" ") })
		if at < 0 || !strings.HasPrefix(rows[at+1], row) {
			t.Fatalf("no box titled %q over %q:\n%s", title, row, strings.Join(rows, "\n"))
		}
	}
	titled("Claude", "│ ❯ request · / command · @N a line")
	p.Type("/sta")
	titled("Command", "│ /sta ")
	p.Press("C-u")
	for range 4 {
		p.Press("BSpace")
	}
	p.Type("@2")
	titled("Answer: Pick one:", "│ ? @2")
}

func TestACommentStartingWithAtDrawsOneAtSign(t *testing.T) {
	p := paneWithPlan(t)
	p.Press("Down", "Down")
	p.Type("@3 and")
	rows := p.Rows()
	yOfRowWith(t, rows, "│ @3 and")
	if screen := strings.Join(rows, "\n"); strings.Contains(screen, "@ @") {
		t.Fatalf("the comment's @ is drawn twice:\n%s", screen)
	}
}

func TestACommentUnderALineIsTypedInABoxNamingTheLine(t *testing.T) {
	p := paneWithPlan(t)
	p.Press("Down", "Down")
	p.Type("why apart?")
	rows := p.Rows()
	at := yOfRowWith(t, rows, "│ @ why apart?")
	if !strings.Contains(rows[at-1], "╭─ Comment on @") || !strings.Contains(rows[at+1], "╰") {
		t.Fatalf("the comment isn't in a box naming its line:\n%s", strings.Join(rows, "\n"))
	}

	p.Press("S-Enter")
	p.Type("and in two lines")
	p.Press("Enter")
	rows = p.Rows()
	at = yOfRowWith(t, rows, "why apart?")
	column := func(row, text string) int { return DisplayWidth(row[:max(strings.Index(row, text), 0)]) }
	if column(rows[at+1], "and in two lines") != column(rows[at], "why apart?") {
		t.Fatalf("the sent comment doesn't show its lines as lines:\n%s", strings.Join(rows, "\n"))
	}
}

func TestOnANarrowPaneTheBoxDropsItsSides(t *testing.T) {
	p := paneWithThirtySteps(t)
	p.Resize(34, 24)
	p.Type("typed on a phone, a narrow pane")
	rows := p.Rows()
	at := slices.IndexFunc(rows, func(row string) bool { return strings.HasPrefix(row, "❯ typed") })
	if at < 0 || !strings.HasPrefix(rows[at-1], "─ Claude ─") || strings.Contains(rows[at], "│") {
		t.Fatalf("the narrow box isn't drawn without sides:\n%s", strings.Join(rows, "\n"))
	}
}
