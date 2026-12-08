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

// BlockChange is a block of the plan added, removed, or changed with most of it kept, its old text
// then paired with the new. A block is one of the lines the plan view selects, by its text.
type BlockChange struct {
	Kind     ChangeKind
	Old, New string
	// The new block's index, for an added or changed one; for a removed one, the index of the new
	// block it was after, -1 at the start.
	NewIndex int
	// For a removed block, the text of the new block it was after, "" at the start.
	AfterBlock string
}

// Comparison is what changed between two versions of a plan, the changes in the new version's order,
// the removed ones where they were.
type Comparison struct {
	Changes []BlockChange
	// How many of the old version's blocks the new one still has, unchanged or changed with most of
	// it kept, wherever they moved to.
	Kept, OldBlocks int
}

// Rewrite is whether the new version kept fewer than half of the old one's blocks: it is shown as a
// new plan rather than as nearly every block changed.
func (c Comparison) Rewrite() bool { return c.Kept*2 < c.OldBlocks }

// mostlyKept is how much of two texts their shared words are, from 0 to 1, as plans.ChangedSpans finds them.
func mostlyKept(old, new string) float64 {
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

// Compare finds the blocks added, removed and changed from oldBlocks to newBlocks. Blocks are matched
// by their text, not their place, so one that only moved hasn't changed; of those left, a new block
// is paired with the old one it keeps most of, if that is more than half.
func Compare(oldBlocks, newBlocks []string) Comparison {
	comparison := Comparison{OldBlocks: len(oldBlocks)}
	oldMatch := make([]int, len(oldBlocks))
	newMatch := make([]int, len(newBlocks))
	for i := range oldMatch {
		oldMatch[i] = -1
	}
	for i := range newMatch {
		newMatch[i] = -1
	}
	unusedOld := map[string][]int{}
	for i, block := range oldBlocks {
		unusedOld[block] = append(unusedOld[block], i)
	}
	for j, block := range newBlocks {
		if found := unusedOld[block]; len(found) > 0 {
			newMatch[j], oldMatch[found[0]] = found[0], j
			unusedOld[block] = found[1:]
			comparison.Kept++
		}
	}
	type pair struct {
		old, new int
		kept     float64
	}
	var pairs []pair
	for i, block := range oldBlocks {
		if oldMatch[i] >= 0 {
			continue
		}
		for j, newBlock := range newBlocks {
			if newMatch[j] < 0 {
				if kept := mostlyKept(block, newBlock); kept > 0.5 {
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
	// A removed block goes after the new block that the old block before it became.
	removedAfter := map[int][]string{}
	after := -1
	for i, block := range oldBlocks {
		if oldMatch[i] >= 0 {
			after = oldMatch[i]
		} else {
			removedAfter[after] = append(removedAfter[after], block)
		}
	}
	removed := func(after int) {
		for _, block := range removedAfter[after] {
			change := BlockChange{Kind: Removed, Old: block, NewIndex: after}
			if after >= 0 {
				change.AfterBlock = newBlocks[after]
			}
			comparison.Changes = append(comparison.Changes, change)
		}
	}
	removed(-1)
	for j, block := range newBlocks {
		switch {
		case newMatch[j] < 0:
			comparison.Changes = append(comparison.Changes, BlockChange{Kind: Added, New: block, NewIndex: j})
		case changed[j]:
			comparison.Changes = append(comparison.Changes, BlockChange{Kind: Changed, Old: oldBlocks[newMatch[j]], New: block, NewIndex: j})
		}
		removed(j)
	}
	return comparison
}
