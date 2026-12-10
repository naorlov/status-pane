package ui

import (
	"fmt"
	"strings"
	"testing"
)

// colouredText is what each coloured span on the rows covers, with its colour, or "dim".
func colouredText(rows []Row) []string {
	var found []string
	for _, row := range rows {
		text := []rune(withoutSpanMarks(row.Text))
		for _, colour := range row.Colours {
			drawn := fmt.Sprint(foreground(colour.Attr))
			if colour.Attr&Dim != 0 {
				drawn = "dim"
			}
			found = append(found, string(text[colour.Start:colour.End])+" "+drawn)
		}
	}
	return found
}

func TestACodeBlockTaggedWithItsLanguageIsDrawnInSyntaxColours(t *testing.T) {
	rows := Wrapped(RenderPlan("```go\nfunc main() { return \"hi\" } // done\n```\n", nil, PlanRenderOptions{Selected: -1}).Rows, 80, nil)
	if rows[0].Text != `  func main() { return "hi" } // done` || rows[0].Attr&Dim != 0 {
		t.Fatalf("drawn as %q, %v", rows[0].Text, rows[0].Attr)
	}
	want := []string{"func 5", "main 4", "return 5", `"hi" 2`, "// done dim"}
	if got := colouredText(rows); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("coloured:\n%s", strings.Join(got, "\n"))
	}
}

func TestACodeBlockWithoutAKnownLanguageIsDrawnDim(t *testing.T) {
	for _, fence := range []string{"```", "```no-such-language"} {
		rows := Wrapped(RenderPlan(fence+"\nfunc main() {}\n```\n", nil, PlanRenderOptions{Selected: -1}).Rows, 80, nil)
		if rows[0].Text != "  func main() {}" || rows[0].Attr&Dim == 0 || len(rows[0].Colours) > 0 {
			t.Fatalf("%s: drawn as %q, %v, %v", fence, rows[0].Text, rows[0].Attr, rows[0].Colours)
		}
	}
}

func TestACodeLineWrappedOntoTwoRowsKeepsItsColoursOnBoth(t *testing.T) {
	rows := Wrapped(RenderPlan("```python\nx = \"a string long enough to wrap\"\n```\n", nil, PlanRenderOptions{Selected: -1}).Rows, 24, nil)
	got := colouredText(rows)
	if len(rows) < 2 || len(got) < 2 || !strings.HasSuffix(got[len(got)-2], " 2") || !strings.HasSuffix(got[len(got)-1], " 2") {
		t.Fatalf("rows:\n%s\ncoloured: %q", strings.Join(rowTexts(rows), "\n"), got)
	}
	if strings.Join(got[len(got)-2:], " ") != `"a string long 2 enough to wrap" 2` {
		t.Fatalf("coloured: %q", got)
	}
}

func TestATabInCodeIsExpandedAndItsColoursStayOnTheirWords(t *testing.T) {
	render := RenderPlan("```go\nfunc f() {\n\treturn 1\n}\n```\n", nil, PlanRenderOptions{Selected: -1})
	rows := Wrapped(render.Rows, 80, nil)
	if rows[1].Text != "        return 1" {
		t.Fatalf("drawn as %q", rows[1].Text)
	}
	if got := colouredText(rows[1:2]); strings.Join(got, ",") != "return 5,1 6" {
		t.Fatalf("coloured: %q", got)
	}
	// A comment names the line as written.
	if render.SelectableLines[1] != "return 1" {
		t.Fatalf("lines: %q", render.SelectableLines)
	}
}

func TestASelectedCodeLineIsDrawnReversedInItsColours(t *testing.T) {
	p := newParallelTestPane(t)
	p.WriteSteps(1, "")
	p.Write(p.SessionFile(".plan"), "# Plan\n\n```bash\necho \"hi\"\n```\n")
	p.Open()
	p.WaitFor(contains(`echo "hi"`))
	p.Press("Down")
	y := yOfRowWith(t, p.Rows(), `echo "hi"`)
	if attr := p.AttrOf(y, `"hi"`); foreground(attr) != 2 || attr&Reverse == 0 {
		t.Fatalf("drawn as %v:\n%s", attr, p.Text())
	}
}
