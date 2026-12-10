package rounds

import (
	"slices"
	"unicode/utf8"

	"pitwall/internal/plans"
)

type ChangeKind string

const (
	Added   ChangeKind = "added"
	Removed ChangeKind = "removed"
	Changed ChangeKind = "changed"
)

// LineChange is a line of the plan added, removed, or changed with most of it kept, its old text
// then paired with the new. A line is one the plan view selects, by its text: a paragraph or list
// item is one line however many lines of the file it wraps over.
type LineChange struct {
	Kind     ChangeKind
	Old, New string
	// The new line's index, for an added or changed one; for a removed one, the index of the new
	// line it was after, -1 at the start.
	NewIndex int
	// For a removed line, the text of the new line it was after, "" at the start.
	AfterLine string
}

// Comparison is what changed between two versions of a plan, the changes in the new version's order,
// the removed ones where they were.
type Comparison struct {
	Changes []LineChange
	// How many of the old version's lines the new one still has, unchanged or changed with most of
	// it kept, wherever they moved to.
	Kept, OldLineCount int
}

// IsRewrite is whether the new version kept fewer than half of the old one's lines: it is shown as a
// new plan rather than as nearly every line changed.
func (c Comparison) IsRewrite() bool { return c.Kept*2 < c.OldLineCount }

// Hunks are the changes in runs of lines next to each other, in order. A removed line counts as next to
// the line it followed.
func (c Comparison) Hunks() [][]LineChange {
	var hunks [][]LineChange
	for i, change := range c.Changes {
		previous := change.NewIndex - 1
		if change.Kind == Removed {
			previous = change.NewIndex
		}
		if i == 0 || c.Changes[i-1].NewIndex != previous {
			hunks = append(hunks, nil)
		}
		hunks[len(hunks)-1] = append(hunks[len(hunks)-1], change)
	}
	return hunks
}

// keptFraction is how much of two texts their shared words are, from 0 to 1, as plans.ChangedSpans finds them.
func keptFraction(old, new string) float64 {
	oldSpans, newSpans, ok := plans.ChangedSpans(old, new)
	if !ok {
		return 0
	}
	total := utf8.RuneCountInString(old) + utf8.RuneCountInString(new)
	changed := 0
	for _, span := range slices.Concat(oldSpans, newSpans) {
		changed += span.End - span.Start
	}
	return float64(total-changed) / float64(max(total, 1))
}

// CompareLines finds the lines added, removed and changed from oldLines to newLines. Lines are matched
// by their text, not their place, so one that only moved hasn't changed; of those left, a new line
// is paired with the old one it keeps most of, if that is more than half.
func CompareLines(oldLines, newLines []string) Comparison {
	comparison := Comparison{OldLineCount: len(oldLines)}
	oldMatch := make([]int, len(oldLines))
	newMatch := make([]int, len(newLines))
	for i := range oldMatch {
		oldMatch[i] = -1
	}
	for i := range newMatch {
		newMatch[i] = -1
	}
	unusedOld := map[string][]int{}
	for i, line := range oldLines {
		unusedOld[line] = append(unusedOld[line], i)
	}
	for j, line := range newLines {
		if found := unusedOld[line]; len(found) > 0 {
			newMatch[j], oldMatch[found[0]] = found[0], j
			unusedOld[line] = found[1:]
			comparison.Kept++
		}
	}
	type pair struct {
		old, new int
		kept     float64
	}
	var pairs []pair
	for i, line := range oldLines {
		if oldMatch[i] >= 0 {
			continue
		}
		for j, newLine := range newLines {
			if newMatch[j] < 0 {
				if kept := keptFraction(line, newLine); kept > 0.5 {
					pairs = append(pairs, pair{i, j, kept})
				}
			}
		}
	}
	slices.SortStableFunc(pairs, func(a, b pair) int {
		switch {
		case a.kept > b.kept:
			return -1
		case a.kept < b.kept:
			return 1
		}
		return 0
	})
	changed := map[int]bool{}
	for _, p := range pairs {
		if oldMatch[p.old] < 0 && newMatch[p.new] < 0 {
			oldMatch[p.old], newMatch[p.new] = p.new, p.old
			changed[p.new] = true
			comparison.Kept++
		}
	}
	// A removed line goes after the new line that the old line before it became.
	removedAfter := map[int][]string{}
	after := -1
	for i, line := range oldLines {
		if oldMatch[i] >= 0 {
			after = oldMatch[i]
		} else {
			removedAfter[after] = append(removedAfter[after], line)
		}
	}
	removed := func(after int) {
		for _, line := range removedAfter[after] {
			change := LineChange{Kind: Removed, Old: line, NewIndex: after}
			if after >= 0 {
				change.AfterLine = newLines[after]
			}
			comparison.Changes = append(comparison.Changes, change)
		}
	}
	removed(-1)
	for j, line := range newLines {
		switch {
		case newMatch[j] < 0:
			comparison.Changes = append(comparison.Changes, LineChange{Kind: Added, New: line, NewIndex: j})
		case changed[j]:
			comparison.Changes = append(comparison.Changes, LineChange{Kind: Changed, Old: oldLines[newMatch[j]], New: line, NewIndex: j})
		}
		removed(j)
	}
	return comparison
}
