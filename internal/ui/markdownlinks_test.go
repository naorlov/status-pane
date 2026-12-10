package ui

import (
	"strings"
	"testing"
)

const pullRequestURL = "https://github.com/example/repo/pull/689"

// linkedText is what each link on the rows covers, with its URL.
func linkedText(rows []Row) []string {
	var found []string
	for _, row := range rows {
		text := []rune(withoutSpanMarks(row.Text))
		for _, link := range row.Links {
			found = append(found, string(text[link.Start:link.End])+" → "+link.URL)
		}
	}
	return found
}

func TestAMarkdownLinkIsDrawnAsItsTextLinkedToItsURL(t *testing.T) {
	rows := Wrapped(RenderPlan("Merged in [#689]("+pullRequestURL+") today.\n", nil, PlanRenderOptions{Selected: -1}).Rows, 80, nil)
	if rows[0].Text != "  Merged in #689 today." {
		t.Fatalf("drawn as %q", rows[0].Text)
	}
	if links := linkedText(rows); len(links) != 1 || links[0] != "#689 → "+pullRequestURL {
		t.Fatalf("links: %q", links)
	}
}

func TestAMarkdownLinkWrappedOntoTwoRowsLinksBothParts(t *testing.T) {
	rows := Wrapped(RenderPlan("Read [the pull request that splits it]("+pullRequestURL+") first.\n", nil, PlanRenderOptions{Selected: -1}).Rows, 24, nil)
	links := linkedText(rows)
	if strings.Join(links, "\n") != "the pull request → "+pullRequestURL+"\nthat splits it → "+pullRequestURL {
		t.Fatalf("rows:\n%s\nlinks: %q", strings.Join(rowTexts(rows), "\n"), links)
	}
}

func TestAMarkdownLinkInATableCellIsSizedAndLinkedByItsText(t *testing.T) {
	plan := "| # | PR | Status |\n|---|---|---|\n| 2 | [#689](" + pullRequestURL + ") | open |\n"
	rows := Wrapped(RenderPlan(plan, nil, PlanRenderOptions{Selected: -1}).Rows, 80, nil)
	want := "  │ 2 │ #689 │ open   │"
	if rows[3].Text != want {
		t.Fatalf("rows:\n%s", strings.Join(rowTexts(rows), "\n"))
	}
	if links := linkedText(rows); len(links) != 1 || links[0] != "#689 → "+pullRequestURL {
		t.Fatalf("links: %q", links)
	}
}

func TestAClickOnAMarkdownLinksTextFindsItsURL(t *testing.T) {
	p := newParallelTestPane(t)
	p.WriteSteps(1, "")
	p.Write(p.SessionFile(".plan"), "# Merging\n\nThe first is [#689]("+pullRequestURL+").\n")
	p.Open()
	text := p.WaitFor(func(text string) bool { return strings.Contains(text, "#689") })
	if strings.Contains(text, "https") {
		t.Fatalf("the URL is drawn:\n%s", text)
	}
	for y, row := range p.Rows() {
		if x := strings.Index(row, "#689"); x >= 0 {
			x = DisplayWidth(row[:x])
			for _, link := range p.model.frame.links {
				if link.y == y && link.x == x && link.n == 4 && link.url == pullRequestURL {
					return
				}
			}
			t.Fatalf("no link on #689 at %d,%d: %+v", x, y, p.model.frame.links)
		}
	}
}
