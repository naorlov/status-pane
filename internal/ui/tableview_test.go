package ui

import (
	"slices"
	"strings"
	"testing"
)

const tablePlan = "# Terminals\n\n| Terminal | Notes |\n|---|---|\n| Rex | no prompt |\n| tmux | `capture-pane` |\n\nAfter the table.\n"

func rowTexts(rows []Row) []string {
	texts := make([]string, len(rows))
	for i, row := range rows {
		texts[i] = row.Text
	}
	return texts
}

func TestATableIsDrawnAsAGridWithEachRowOneItem(t *testing.T) {
	got := RenderPlan(tablePlan, nil, PlanRenderOptions{Selected: -1})
	want := []string{
		"Terminals",
		"",
		"  ┌──────────┬──────────────┐",
		"  │ Terminal │ Notes        │",
		"  ├──────────┼──────────────┤",
		"  │ Rex      │ no prompt    │",
		"  ├──────────┼──────────────┤",
		"  │ tmux     │ capture-pane │",
		"  └──────────┴──────────────┘",
		"",
		"  After the table.",
	}
	if texts := rowTexts(Wrapped(got.Rows, 80, nil)); !slices.Equal(texts, want) {
		t.Fatalf("rows:\n%s", strings.Join(texts, "\n"))
	}
	items := []string{"# Terminals", "| Terminal | Notes |", "| Rex | no prompt |", "| tmux | `capture-pane` |", "After the table."}
	if !slices.Equal(got.SelectableLines, items) {
		t.Fatalf("items: %q", got.SelectableLines)
	}
	if header := got.Rows[3]; header.Attr != Bold {
		t.Fatalf("header %q has attr %v", header.Text, header.Attr)
	}
	if border := got.Rows[2]; border.Attr != Dim {
		t.Fatalf("border %q has attr %v", border.Text, border.Attr)
	}
}

func TestANarrowTableWrapsEachCellInsideItsColumn(t *testing.T) {
	width := 24
	got := RenderPlan(tablePlan, nil, PlanRenderOptions{Selected: 3, Width: width})
	var sources []int
	rows := Wrapped(got.Rows, width, &sources)
	for _, row := range rows {
		if DisplayWidth(row.Text) > width-1 {
			t.Fatalf("row %q is wider than %d:\n%s", row.Text, width-1, strings.Join(rowTexts(rows), "\n"))
		}
	}
	tmux := got.SelectableLineRows[3]
	var selected []string
	for i, row := range rows {
		if sources[i] == tmux {
			selected = append(selected, row.Text)
			if row.Attr&Reverse == 0 {
				t.Fatalf("row %q of the selected table row isn't reversed", row.Text)
			}
		}
	}
	if want := []string{"  │ tmux    │ capture │", "  │         │ -pane   │"}; !slices.Equal(selected, want) {
		t.Fatalf("the selected row is drawn as %q, want %q", selected, want)
	}
}

func TestATableWithoutRoomOrADelimiterRowIsDrawnAsPlainLines(t *testing.T) {
	got := RenderPlan(tablePlan, nil, PlanRenderOptions{Selected: -1, Width: 12})
	if texts := rowTexts(got.Rows); !slices.Contains(texts, "  | Terminal | Notes |") || slices.ContainsFunc(texts, func(text string) bool { return strings.Contains(text, "┌") }) {
		t.Fatalf("too narrow for a grid:\n%s", strings.Join(texts, "\n"))
	}
	got = RenderPlan("| a | b |\n- an item\n", nil, PlanRenderOptions{Selected: -1})
	if texts := rowTexts(got.Rows); !slices.Equal(texts, []string{"  | a | b |", "  • an item"}) {
		t.Fatalf("without a delimiter:\n%s", strings.Join(texts, "\n"))
	}
}

func TestANarrowTableBreaksCellsBetweenWordsAndKeepsShortWordsWhole(t *testing.T) {
	plan := "| Commits | Status |\n|---|---|\n| 2 | open, 1 queued (cleanup), awaiting review |\n"
	width := 30
	rows := rowTexts(Wrapped(RenderPlan(plan, nil, PlanRenderOptions{Selected: -1, Width: width}).Rows, width, nil))
	want := []string{
		"  ┌─────────┬───────────────┐",
		"  │ Commits │ Status        │",
		"  ├─────────┼───────────────┤",
		"  │ 2       │ open, 1       │",
		"  │         │ queued        │",
		"  │         │ (cleanup),    │",
		"  │         │ awaiting      │",
		"  │         │ review        │",
		"  └─────────┴───────────────┘",
	}
	if !slices.Equal(rows, want) {
		t.Fatalf("rows:\n%s", strings.Join(rows, "\n"))
	}
}

func TestAWordWiderThanItsColumnStartsARowAndIsCutToTheColumn(t *testing.T) {
	if got := wrapCell("see split/fix-create-schema-keeps-owner", 12); !slices.Equal(got, []string{"see", "split/fix-", "create-", "schema-", "keeps-owner"}) {
		t.Fatalf("wrapped as %q", got)
	}
	if got := wrapCell("abcdefghij", 4); !slices.Equal(got, []string{"abcd", "efgh", "ij"}) {
		t.Fatalf("wrapped as %q", got)
	}
}
