package ui

import (
	"strings"
	"testing"
)

const readingPlan = "# Reading\n\n" +
	"The pane keeps a paragraph to a column the eye can follow, however wide the terminal is, and leaves the room on both sides of it empty, so that no line runs on. See [the docs](https://example.com/docs).\n\n" +
	"| Terminal | Notes |\n|---|---|\n| Rex | no prompt |\n\n" +
	"| Step | What it does | Where |\n|---|---|---|\n| one | reads the plan file from the session's directory every time it changes on disk, then lays it out again | the frame |\n\n" +
	"After the tables.\n"

// widePaneWithPlan is a pane wide enough for the reading column with the list of plans hidden, showing readingPlan.
func widePaneWithPlan(t *testing.T, width int) (*testPane, []string) {
	return widePaneShowing(t, width, readingPlan, "After the tables")
}

// widePaneShowing is widePaneWithPlan with plan in place of readingPlan, once last is shown.
func widePaneShowing(t *testing.T, width int, plan, waitFor string) (*testPane, []string) {
	p := newParallelTestPane(t)
	p.WriteSteps(1, "")
	p.Write(p.SessionFile(".plan"), plan)
	p.Open()
	p.Resize(width, 30)
	p.WaitFor(contains(waitFor))
	if p.model.frame.left > 0 {
		p.Press("C-b")
	}
	return p, p.Rows()
}

func firstAndLastColumn(row string) (int, int) {
	trimmed := strings.TrimLeft(row, " ")
	first := len(row) - len(trimmed)
	return first, first + DisplayWidth(trimmed) - 1
}

// textMiddle is the column in the middle of the text a body width columns wide has right of its gutter.
func textMiddle(width int) int {
	return LabelGutterWidth + (UsableWidth(width)-LabelGutterWidth-1)/2
}

func TestOnAWidePaneTheTextKeepsToACentredColumnOfReadingWidth(t *testing.T) {
	p, rows := widePaneWithPlan(t, 200)
	textArea := UsableWidth(200) - LabelGutterWidth - 1
	textLeft := LabelGutterWidth + (textArea-ReadingWidth)/2
	first := yOfRowWith(t, rows, "The pane keeps")
	if x, _ := firstAndLastColumn(rows[first]); x != textLeft+2 {
		t.Fatalf("the paragraph starts at %d, want %d:\n%s", x, textLeft+2, p.Text())
	}
	for y := first; rows[y] != ""; y++ {
		if _, last := firstAndLastColumn(rows[y]); last >= textLeft+ReadingWidth {
			t.Fatalf("row %q runs past the column, to %d:\n%s", rows[y], last, p.Text())
		}
	}
	if !strings.Contains(rows[first+1], "  ") || rows[first+1] == "" {
		t.Fatalf("the paragraph isn't wrapped:\n%s", p.Text())
	}
	if middle := textLeft + ReadingWidth/2; middle != textMiddle(200) {
		t.Fatalf("the column's middle is %d, the text area's %d", middle, textMiddle(200))
	}
}

func TestOnAWidePaneANarrowTableIsCentredAndAWideOneTakesTheRoomItNeeds(t *testing.T) {
	p, rows := widePaneWithPlan(t, 200)
	for _, part := range []string{"│ Rex ", "reads the plan file from the session's directory every time it changes on disk, then lays it out again"} {
		y := yOfRowWith(t, rows, part)
		first, last := firstAndLastColumn(rows[y])
		// The table's own two columns of indent put it a column right of the middle.
		if middle := (first - 2 + last) / 2; middle < textMiddle(200)-1 || middle > textMiddle(200)+1 {
			t.Fatalf("the table row %q spans %d to %d, centred on %d, not %d:\n%s", part, first, last, middle, textMiddle(200), p.Text())
		}
	}
	if y := yOfRowWith(t, rows, "reads the plan file"); DisplayWidth(strings.TrimSpace(rows[y])) <= ReadingWidth {
		t.Fatalf("the wide table keeps to the column:\n%s", p.Text())
	}
}

func TestAPaneNoWiderThanTheColumnAndItsGutterStartsTextRightOfTheGutter(t *testing.T) {
	width := ReadingWidth + LabelGutterWidth + 1 + (RightMarginWidth - 1)
	p, rows := widePaneWithPlan(t, width)
	for _, part := range []string{"The pane keeps", "│ Rex ", "After the tables"} {
		row := rows[yOfRowWith(t, rows, part)]
		if x := DisplayWidth(row[:strings.Index(row, part)]); x != LabelGutterWidth+2 {
			t.Fatalf("%q starts at %d, not right of the gutter:\n%s", part, x, p.Text())
		}
	}
	if y := yOfRowWith(t, rows, "reads the plan"); DisplayWidth(rows[y]) > UsableWidth(width)-1 || strings.Contains(rows[y], "lays it out") {
		t.Fatalf("the wide table isn't fitted to the pane:\n%s", p.Text())
	}
}

func TestAClickOnACentredLineSelectsItAndItsLinkIsWhereItIsDrawn(t *testing.T) {
	p, rows := widePaneWithPlan(t, 200)
	y := yOfRowWith(t, rows, "After the tables")
	x, _ := firstAndLastColumn(rows[y])
	p.Click(x+3, y)
	if got := p.SelectedRow(); got != "After the tables." {
		t.Fatalf("the click selected %q:\n%s", got, p.Text())
	}
	p.Type("@")
	rows = p.Rows()
	if y := yOfRowWith(t, rows, "After the tables"); !strings.Contains(rows[y][:strings.Index(rows[y], "After")], "@") {
		t.Fatalf("no @N beside the centred line:\n%s", p.Text())
	}
	if box := rows[yOfRowWith(t, rows, "Comment on")]; strings.Index(box, "╭") <= x-2 {
		t.Fatalf("the comment box isn't under the centred line:\n%s", p.Text())
	}
	y = yOfRowWith(t, rows, "the docs")
	x = DisplayWidth(rows[y][:strings.Index(rows[y], "the docs")])
	for _, link := range p.model.frame.links {
		if link.y == y && link.x == x && link.url == "https://example.com/docs" {
			return
		}
	}
	t.Fatalf("no link on the docs at %d,%d: %+v", x, y, p.model.frame.links)
}

func TestAClickInTheLaterTabOnAWidePanePutsTheCaretWhereItClicked(t *testing.T) {
	p, _, _ := paneWithIdeas(t, "First idea\n", "Second idea\n")
	p.Resize(200, 30)
	rows := p.Rows()
	y := yOfRowWith(t, rows, "Second idea")
	x := DisplayWidth(rows[y][:strings.Index(rows[y], "idea")])
	if first, _ := firstAndLastColumn(rows[y]); first <= LabelGutterWidth+2 {
		t.Fatalf("the ideas aren't in the centred column:\n%s", p.Text())
	}
	p.Click(x, y)
	if cursorX, cursorY := p.Cursor(); cursorX != x || cursorY != y {
		t.Fatalf("the caret is at %d,%d, not at the click, %d,%d:\n%s", cursorX, cursorY, x, y, p.Text())
	}
}

var codePlan = "# Code\n\n" +
	"- A list item with a drawing under it:\n\n" +
	"  ```\n" +
	"  ┌─ Core ─────┐\n" +
	"  │ sql, rpc   │\n" +
	"  └─────┬──────┘\n" +
	"        │ uses\n" +
	"  ```\n\n" +
	"```go\n" +
	"func readsTheWholeLine() { return \"" + strings.Repeat("a long string literal ", 6) + "\" }\n" +
	"```\n\n" +
	"After the code.\n"

func TestOnAWidePaneACodeBlockIsCentredWholeWithItsLinesAligned(t *testing.T) {
	p, rows := widePaneShowing(t, 200, codePlan, "After the code")
	top := yOfRowWith(t, rows, "┌─ Core")
	first, last := firstAndLastColumn(rows[top])
	// The block's two columns of indent and the list item's two put it two columns right of the middle.
	if middle := (first - 4 + last) / 2; middle < textMiddle(200)-1 || middle > textMiddle(200)+1 {
		t.Fatalf("the drawing spans %d to %d, centred on %d, not %d:\n%s", first, last, middle, textMiddle(200), p.Text())
	}
	for y, part := range map[int]string{top + 1: "│ sql", top + 2: "└", top + 3: "│ uses"} {
		want := first
		if part == "│ uses" {
			want = first + 6
		}
		if x := DisplayWidth(rows[y][:strings.Index(rows[y], part)]); x != want {
			t.Fatalf("%q starts at %d, not %d, under the drawing's top:\n%s", part, x, want, p.Text())
		}
	}
	y := yOfRowWith(t, rows, "func readsTheWholeLine")
	if !strings.Contains(rows[y], strings.TrimSpace(strings.Repeat("a long string literal ", 6))) {
		t.Fatalf("the code line wider than the column is wrapped:\n%s", p.Text())
	}
}

func TestOnAPaneNoWiderThanTheColumnACodeBlockStartsRightOfTheGutter(t *testing.T) {
	width := ReadingWidth + LabelGutterWidth + 1 + (RightMarginWidth - 1)
	p, rows := widePaneShowing(t, width, codePlan, "After the code")
	row := rows[yOfRowWith(t, rows, "┌─ Core")]
	if x := DisplayWidth(row[:strings.Index(row, "┌")]); x != LabelGutterWidth+4 {
		t.Fatalf("the drawing starts at %d, not right of the gutter:\n%s", x, p.Text())
	}
}

func TestAClickOnACentredCodeLineSelectsIt(t *testing.T) {
	p, rows := widePaneShowing(t, 200, codePlan, "After the code")
	y := yOfRowWith(t, rows, "│ sql")
	p.Click(DisplayWidth(rows[y][:strings.Index(rows[y], "sql")]), y)
	if got := p.SelectedRow(); !strings.Contains(got, "│ sql, rpc   │") {
		t.Fatalf("the click selected %q:\n%s", got, p.Text())
	}
}

func TestOnAWidePaneTheChangeBarOfACentredBlockKeepsToTheReadingColumn(t *testing.T) {
	screen := NewScreen(200, 3)
	body := []Row{
		{Text: "A changed paragraph", ChangeBar: true},
		{Text: "a changed code line", ChangeBar: true, CentredWidth: 20},
		{Text: strings.Repeat("w", 190), ChangeBar: true, CentredWidth: 190},
	}
	Draw(screen, body, nil, 0, nil, DrawOptions{KeepToReadingColumn: true})
	paragraphBar := strings.Index(screen.Text(0), ChangedLineBar)
	if codeBar := strings.Index(screen.Text(1), ChangedLineBar); codeBar != paragraphBar {
		t.Fatalf("the code line's bar is at byte %d, the paragraph's at %d:\n%s\n%s", codeBar, paragraphBar, screen.Text(0), screen.Text(1))
	}
	wideBlockLine := screen.Text(2)
	if bar, textStart := strings.Index(wideBlockLine, ChangedLineBar), strings.Index(wideBlockLine, "w"); bar < 0 || bar > paragraphBar || bar > textStart {
		t.Fatalf("a block wider than the reading column has its bar at byte %d, its text at byte %d: %q", bar, textStart, wideBlockLine)
	}
}

var codeBlocksPlan = "# Code\n\nThe paragraph's text.\n\n" +
	"```python\ndef short():\n    pass\n```\n\n" +
	"```python\ndef a_longer_function_name(with_arguments, and_more_of_them):\n    pass\n```\n\n" +
	"```go\nfunc readsTheWholeLine() { return \"" + strings.Repeat("a long string literal ", 6) + "\" }\n```\n\n" +
	"After the code.\n"

func TestOnAWidePaneACodeBlockThatFitsTheColumnIsIndentedFromTheTextAndAWiderOneIsCentred(t *testing.T) {
	p, rows := widePaneShowing(t, 220, codeBlocksPlan, "After the code")
	textStart, _ := firstAndLastColumn(rows[yOfRowWith(t, rows, "The paragraph's text.")])
	for _, line := range []string{"def short", "def a_longer_function_name"} {
		if x, _ := firstAndLastColumn(rows[yOfRowWith(t, rows, line)]); x != textStart+CodeBlockIndent {
			t.Fatalf("%q starts at %d, not %d right of the text at %d:\n%s", line, x, CodeBlockIndent, textStart, p.Text())
		}
	}
	first, last := firstAndLastColumn(rows[yOfRowWith(t, rows, "func readsTheWholeLine")])
	if first >= textStart || (first+last)/2 < textMiddle(220)-1 || (first+last)/2 > textMiddle(220)+1 {
		t.Fatalf("the code line wider than the column spans %d to %d, not centred on %d:\n%s", first, last, textMiddle(220), p.Text())
	}
}
