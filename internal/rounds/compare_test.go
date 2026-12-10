package rounds

import (
	"cmp"
	"reflect"
	"testing"
)

func TestALineThatOnlyMovedIsNoChange(t *testing.T) {
	got := CompareLines([]string{"# Plan", "## Context", "Why.", "## Decision", "What."}, []string{"# Plan", "## Decision", "What.", "## Context", "Why."})
	if len(got.Changes) != 0 || got.Kept != 5 || got.IsRewrite() {
		t.Fatalf("CompareLines = %+v", got)
	}
}

func TestLinesAreAddedRemovedOrChangedWhenMostOfThemStays(t *testing.T) {
	old := []string{"# Plan", "Keep the plan apart from the status.", "Drop the old pane.", "## Open questions", "- [ ] Keep every approved plan?"}
	new := []string{"# Plan", "Keep the plan apart from the status file.", "## Open questions", "- [x] Keep every approved plan?", "- [ ] Name the file?"}
	want := []LineChange{
		{Kind: Changed, Old: "Keep the plan apart from the status.", New: "Keep the plan apart from the status file.", NewIndex: 1},
		{Kind: Removed, Old: "Drop the old pane.", NewIndex: 1, AfterLine: "Keep the plan apart from the status file."},
		{Kind: Changed, Old: "- [ ] Keep every approved plan?", New: "- [x] Keep every approved plan?", NewIndex: 3},
		{Kind: Added, New: "- [ ] Name the file?", NewIndex: 4},
	}
	got := CompareLines(old, new)
	if !reflect.DeepEqual(got.Changes, want) {
		t.Fatalf("Compare =\n%+v\nnot\n%+v", got.Changes, want)
	}
	if got.Kept != 4 || got.IsRewrite() {
		t.Fatalf("kept %d of %d, rewrite %v", got.Kept, got.OldLineCount, got.IsRewrite())
	}
}

func TestALineThatKeptLittleIsRemovedAndAnotherAdded(t *testing.T) {
	got := CompareLines([]string{"# Plan", "Use a queue of comments."}, []string{"# Plan", "Hand every comment over at once."})
	want := []LineChange{{Kind: Removed, Old: "Use a queue of comments.", NewIndex: 0, AfterLine: "# Plan"}, {Kind: Added, New: "Hand every comment over at once.", NewIndex: 1}}
	if !reflect.DeepEqual(got.Changes, want) {
		t.Fatalf("CompareLines = %+v", got.Changes)
	}
}

func TestTheSameTextTwiceIsMatchedOnceEach(t *testing.T) {
	got := CompareLines([]string{"- [ ] TBD", "- [ ] TBD"}, []string{"- [ ] TBD"})
	if want := []LineChange{{Kind: Removed, Old: "- [ ] TBD", NewIndex: 0, AfterLine: "- [ ] TBD"}}; !reflect.DeepEqual(got.Changes, want) {
		t.Fatalf("CompareLines = %+v", got.Changes)
	}
}

func TestAVersionThatKeptFewerThanHalfOfTheLinesIsARewrite(t *testing.T) {
	old := []string{"# Plan", "One.", "Two.", "Three."}
	if got := CompareLines(old, []string{"# Plan", "One.", "Something else.", "Another thing."}); got.IsRewrite() {
		t.Fatal("half the lines kept is no rewrite")
	}
	if got := CompareLines(old, []string{"# Plan: reworded", "One, reworded.", "Two, reworded.", "Three, reworded."}); got.IsRewrite() {
		t.Fatal("every line reworded, most of each kept, is no rewrite")
	}
	if got := CompareLines(old, []string{"# Plan", "Something else.", "Another thing.", "A third."}); !got.IsRewrite() {
		t.Fatal("one line in four kept is a rewrite")
	}
	if got := CompareLines(nil, []string{"# Plan"}); got.IsRewrite() {
		t.Fatal("a first version is no rewrite")
	}
}

func TestHunksAreRunsOfChangesWithNoUnchangedLineBetween(t *testing.T) {
	old := []string{"# Plan", "- [ ] One", "- [ ] Two", "Drop this.", "- [ ] Three", "Keep this.", "And this.", "Remove me."}
	new := []string{"# Plan", "- [x] One", "- [ ] Two", "- [ ] Two and a half", "- [ ] Three", "Keep this.", "Added at the end."}
	var got [][]string
	for _, hunk := range CompareLines(old, new).Hunks() {
		var texts []string
		for _, change := range hunk {
			texts = append(texts, string(change.Kind)+" "+cmp.Or(change.New, change.Old))
		}
		got = append(got, texts)
	}
	want := [][]string{
		{"changed - [x] One"},
		{"removed Drop this.", "added - [ ] Two and a half"},
		{"removed And this.", "removed Remove me.", "added Added at the end."},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Hunks =\n%q\nnot\n%q", got, want)
	}
}
