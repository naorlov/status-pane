package rounds

import (
	"slices"
	"strings"

	"pitwall/internal/plans"
)

// selectableLines are a plan's lines that aren't blank, as the plan view selects them.
func selectableLines(text string) []plans.Line {
	return slices.DeleteFunc(plans.Lines(text, true), func(line plans.Line) bool { return strings.TrimSpace(line.Text) == "" })
}

// WithLineChangeApplied is reviewed, a plan's text as the user has reviewed it, with one line's change
// from reviewed to shown applied: a changed line's new text in place of its old, an added line after the
// nearest line before it in shown that reviewed also has, or at the top, a removed line gone. What it puts in has a blank line on each
// side, so it stays a line of its own rather than continuing the paragraph next to it.
func WithLineChangeApplied(reviewed, shown string, change LineChange) string {
	source, lines := plans.SplitLines(reviewed), selectableLines(reviewed)
	shownSource, shownLines := plans.SplitLines(shown), selectableLines(shown)
	find := func(item string) int {
		return slices.IndexFunc(lines, func(line plans.Line) bool { return strings.TrimSpace(line.Text) == item })
	}
	splice := func(start, end int, with []string) string {
		if with != nil {
			with = slices.Concat([]string{""}, with, []string{""})
		}
		return strings.Join(slices.Concat(source[:start], with, source[end:]), "\n") + "\n"
	}
	newSource := func() []string {
		if change.NewIndex < 0 || change.NewIndex >= len(shownLines) {
			return nil
		}
		line := shownLines[change.NewIndex]
		return slices.Clone(shownSource[line.Start:line.End])
	}
	switch change.Kind {
	case Removed:
		if i := find(change.Old); i >= 0 {
			return splice(lines[i].Start, lines[i].End, nil)
		}
	case Changed:
		if i, with := find(change.Old), newSource(); i >= 0 && with != nil {
			return splice(lines[i].Start, lines[i].End, with)
		}
	case Added:
		with := newSource()
		if with == nil {
			break
		}
		at := 0
		for before := change.NewIndex - 1; before >= 0; before-- {
			if i := find(strings.TrimSpace(shownLines[before].Text)); i >= 0 {
				at = lines[i].End
				break
			}
		}
		return splice(at, at, with)
	}
	return reviewed
}
