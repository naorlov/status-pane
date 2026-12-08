package plans

import (
	"regexp"
	"strings"
)

var tableDelimiterCellPattern = regexp.MustCompile(`^:?-+:?$`)

// IsTableRow is whether a line, outside code, is a row of a Markdown table: it starts with a |.
func IsTableRow(source string) bool {
	return strings.HasPrefix(lstrip(source), "|")
}

// IsTableDelimiterRow is whether a table row is the line of dashes under a table's header, as in |---|:-:|.
func IsTableDelimiterRow(source string) bool {
	cells := splitTableRow(source)
	for _, cell := range cells {
		if !tableDelimiterCellPattern.MatchString(cell) {
			return false
		}
	}
	return len(cells) > 0
}

// TableCells are a table row's cells as drawn: trimmed, without their bold and code marks, an
// escaped \| as a |.
func TableCells(source string) []string {
	cells := splitTableRow(source)
	for i, cell := range cells {
		cells[i] = withoutInlineMarkup(strings.ReplaceAll(cell, `\|`, "|"))
	}
	return cells
}

func splitTableRow(source string) []string {
	row := strings.TrimPrefix(strip(source), "|")
	if strings.HasSuffix(row, "|") && !strings.HasSuffix(row, `\|`) {
		row = row[:len(row)-1]
	}
	var cells []string
	start := 0
	for i := 0; i < len(row); i++ {
		switch {
		case row[i] == '\\':
			i++
		case row[i] == '|':
			cells = append(cells, strip(row[start:i]))
			start = i + 1
		}
	}
	return append(cells, strip(row[start:]))
}
