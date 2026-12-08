package ui

import (
	"strings"
	"testing"

	"pitwall/internal/answers"
)

func cardTexts(rows []BoxRow) []string {
	texts := make([]string, len(rows))
	for i, row := range rows {
		texts[i] = row.Text
	}
	return texts
}

func TestAnAnswerCardHasTheQuestionAndHowManyAreNotDismissedInItsBorder(t *testing.T) {
	notDismissed := []answers.Answer{{Question: "Why are the tests slow?", Text: "The disk."}, {Question: "Which tab?", Text: "The plan's."}}
	rows := AnswerCardRows(notDismissed, 50, 10)
	want := []string{
		"╭─ Why are the tests slow? · 1 of 2 ─────────────╮",
		"│   The disk.                                    │",
		"│ Ctrl+Y dismisses · Enter shows all answers     │",
		"╰────────────────────────────────────────────────╯",
	}
	if texts := cardTexts(rows); strings.Join(texts, "\n") != strings.Join(want, "\n") {
		t.Fatalf("card:\n%s", strings.Join(texts, "\n"))
	}
}

func TestALongAnswerIsCutAndATooLongQuestionShortened(t *testing.T) {
	notDismissed := []answers.Answer{{Question: strings.Repeat("word ", 20), Text: strings.Repeat("A paragraph.\n\n", 10)}}
	rows := AnswerCardRows(notDismissed, 50, 6)
	texts := cardTexts(rows)
	if len(rows) != 6 {
		t.Fatalf("%d rows, want 6:\n%s", len(rows), strings.Join(texts, "\n"))
	}
	for _, width := range []int{50, 24} {
		for _, text := range cardTexts(AnswerCardRows(notDismissed, width, 6)) {
			if DisplayWidth(text) != width {
				t.Fatalf("row %q is %d wide, want %d", text, DisplayWidth(text), width)
			}
		}
	}
	if !strings.Contains(texts[0], "…") || !strings.HasSuffix(texts[0], "╮") {
		t.Fatalf("the question isn't shortened: %q", texts[0])
	}
	if !strings.Contains(texts[3], "… the rest in the Answers tab") || !strings.Contains(texts[4], "Enter shows it in full") {
		t.Fatalf("the cut answer:\n%s", strings.Join(texts, "\n"))
	}
}
