package ui

import (
	"strings"
	"testing"
)

func TestTabsThatDontFitAreCutOffAroundTheCurrentOneAndAClickOnTheLeftArrowGoesToTheTabCutOffBeforeIt(t *testing.T) {
	p := newParallelTestPane(t)
	p.WriteSteps(2, "")
	p.Open()
	p.Resize(100, 20)
	if row := p.Rows()[0]; strings.ContainsAny(row, "◀▶") || !strings.Contains(row, "Later") {
		t.Fatalf("tabs that fit are cut off: %q", row)
	}
	p.Resize(30, 20)
	if row := p.Rows()[0]; strings.Contains(row, "◀") || !strings.Contains(row, "▶") || !strings.Contains(row, "Status") {
		t.Fatalf("the first tab's row: %q", row)
	}
	p.Type("/later")
	p.Press("Enter")
	row := p.Rows()[0]
	if !strings.HasPrefix(row, "◀") || strings.Contains(row, "▶") || !strings.Contains(row, "Later") || strings.Contains(row, "Status") {
		t.Fatalf("the last tab's row: %q", row)
	}
	p.Click(0, 0)
	if p.model.tab == "Later" || !strings.Contains(p.Rows()[0], "Plan") {
		t.Fatalf("◀ didn't go to the tab cut off before it: on %s, %q", p.model.tab, p.Rows()[0])
	}
}

func TestAClickOnTheRightArrowGoesToTheTabCutOffAfterIt(t *testing.T) {
	p := newParallelTestPane(t)
	p.WriteSteps(2, "")
	p.Open()
	p.Resize(30, 20)
	row := p.Rows()[0]
	if strings.Contains(row, "Changes") {
		t.Fatalf("Changes fits: %q", row)
	}
	p.Click(len([]rune(row[:strings.Index(row, "▶")])), 0)
	if p.model.tab != "Changes" || !strings.Contains(p.Rows()[0], "Changes") {
		t.Fatalf("▶ went to %s: %q", p.model.tab, p.Rows()[0])
	}
}
