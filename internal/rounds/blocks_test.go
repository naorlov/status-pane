package rounds

import (
	"reflect"
	"testing"
)

func TestABlockThatOnlyMovedIsNoChange(t *testing.T) {
	got := Compare([]string{"# Plan", "## Context", "Why.", "## Decision", "What."}, []string{"# Plan", "## Decision", "What.", "## Context", "Why."})
	if len(got.Changes) != 0 || got.Kept != 5 || got.Rewrite() {
		t.Fatalf("Compare = %+v", got)
	}
}

func TestBlocksAreAddedRemovedOrChangedWhenMostOfThemStays(t *testing.T) {
	old := []string{"# Plan", "Keep the plan apart from the status.", "Drop the old pane.", "## Open questions", "- [ ] Keep every approved plan?"}
	new := []string{"# Plan", "Keep the plan apart from the status file.", "## Open questions", "- [x] Keep every approved plan?", "- [ ] Name the file?"}
	want := []BlockChange{
		{Kind: Changed, Old: "Keep the plan apart from the status.", New: "Keep the plan apart from the status file.", NewIndex: 1},
		{Kind: Removed, Old: "Drop the old pane.", NewIndex: 1, AfterBlock: "Keep the plan apart from the status file."},
		{Kind: Changed, Old: "- [ ] Keep every approved plan?", New: "- [x] Keep every approved plan?", NewIndex: 3},
		{Kind: Added, New: "- [ ] Name the file?", NewIndex: 4},
	}
	got := Compare(old, new)
	if !reflect.DeepEqual(got.Changes, want) {
		t.Fatalf("Compare =\n%+v\nnot\n%+v", got.Changes, want)
	}
	if got.Kept != 4 || got.Rewrite() {
		t.Fatalf("kept %d of %d, rewrite %v", got.Kept, got.OldBlocks, got.Rewrite())
	}
}

func TestABlockThatKeptLittleIsRemovedAndAnotherAdded(t *testing.T) {
	got := Compare([]string{"# Plan", "Use a queue of comments."}, []string{"# Plan", "Hand every comment over at once."})
	want := []BlockChange{{Kind: Removed, Old: "Use a queue of comments.", NewIndex: 0, AfterBlock: "# Plan"}, {Kind: Added, New: "Hand every comment over at once.", NewIndex: 1}}
	if !reflect.DeepEqual(got.Changes, want) {
		t.Fatalf("Compare = %+v", got.Changes)
	}
}

func TestTheSameTextTwiceIsMatchedOnceEach(t *testing.T) {
	got := Compare([]string{"- [ ] TBD", "- [ ] TBD"}, []string{"- [ ] TBD"})
	if want := []BlockChange{{Kind: Removed, Old: "- [ ] TBD", NewIndex: 0, AfterBlock: "- [ ] TBD"}}; !reflect.DeepEqual(got.Changes, want) {
		t.Fatalf("Compare = %+v", got.Changes)
	}
}

func TestAVersionThatKeptFewerThanHalfOfTheBlocksIsARewrite(t *testing.T) {
	old := []string{"# Plan", "One.", "Two.", "Three."}
	if got := Compare(old, []string{"# Plan", "One.", "Something else.", "Another thing."}); got.Rewrite() {
		t.Fatal("half the blocks kept is no rewrite")
	}
	if got := Compare(old, []string{"# Plan: reworded", "One, reworded.", "Two, reworded.", "Three, reworded."}); got.Rewrite() {
		t.Fatal("every block reworded, most of each kept, is no rewrite")
	}
	if got := Compare(old, []string{"# Plan", "Something else.", "Another thing.", "A third."}); !got.Rewrite() {
		t.Fatal("one block in four kept is a rewrite")
	}
	if got := Compare(nil, []string{"# Plan"}); got.Rewrite() {
		t.Fatal("a first version is no rewrite")
	}
}
