package plans

import (
	"slices"
	"testing"
)

func TestTableCellsAreTrimmedWithoutMarkupAndKeepAnEscapedPipe(t *testing.T) {
	if got := TableCells("  | **Rex** | `a \\| b` |  "); !slices.Equal(got, []string{"Rex", "a | b"}) {
		t.Fatalf("cells: %q", got)
	}
	if got := TableCells("| one | | three"); !slices.Equal(got, []string{"one", "", "three"}) {
		t.Fatalf("cells without the closing pipe: %q", got)
	}
}

func TestATableDelimiterRowIsOnlyDashesWithColons(t *testing.T) {
	for source, want := range map[string]bool{"|---|:-:|--:|": true, "| --- | :--- |": true, "| a | b |": false, "|---| x |": false, "- an item": false} {
		if got := IsTableDelimiterRow(source); got != want {
			t.Fatalf("IsTableDelimiter(%q) = %v", source, got)
		}
	}
}
