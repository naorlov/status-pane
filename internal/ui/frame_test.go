package ui

import (
	"slices"
	"testing"
)

func TestAReviewCommentOnACommitsFileKeepsItsLineInTheComment(t *testing.T) {
	var texts []string
	for _, row := range reviewRows([]request{
		{text: `@commit abc1234 src/x.go:12 ("two") typo`, mark: "▶"},
		{text: "@commit abc1234 why this?", mark: "▶"},
	}, 60) {
		texts = append(texts, row.Text)
	}
	want := []string{"", "Review", "  commit abc1234 src/x.go", `    ▶ :12 ("two") typo`, "  commit abc1234", "    ▶ why this?"}
	if !slices.Equal(texts, want) {
		t.Errorf("got %q, want %q", texts, want)
	}
}
