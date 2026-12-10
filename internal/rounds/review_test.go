package rounds

import (
	"reflect"
	"strings"
	"testing"

	"pitwall/internal/plans"
)

const reviewedPlan = `# Plan

## Decision
Keep the plan apart
from the status.

- First
- Second

` + "```" + `
code line
` + "```" + `

## Open questions
- [ ] Keep every approved plan?
- [x] Name of the file
`

// selectable are a plan's lines that are not blank, as the plan view selects them.
func selectable(text string) []string {
	var found []string
	for _, line := range plans.Lines(text, true) {
		if item := strings.TrimSpace(line.Text); item != "" {
			found = append(found, item)
		}
	}
	return found
}

func TestWithLineChangeAppliedTakesOneLinesChangeIntoTheReviewedVersion(t *testing.T) {
	shown := strings.NewReplacer(
		"Keep the plan apart\nfrom the status.", "Keep the plan apart\nfrom the status file.",
		"- First\n", "- First\n- Between\n",
		"code line\n", "code line\nnew code\n",
		"- [x] Name of the file\n", "",
	).Replace(reviewedPlan)
	all := CompareLines(selectable(reviewedPlan), selectable(shown)).Changes
	if len(all) != 4 {
		t.Fatalf("the changes to review: %+v", all)
	}
	for i, change := range all {
		reviewed := WithLineChangeApplied(reviewedPlan, shown, change)
		left := CompareLines(selectable(reviewed), selectable(shown)).Changes
		want := append(append([]LineChange{}, all[:i]...), all[i+1:]...)
		if len(left) != len(want) {
			t.Fatalf("reviewing %+v leaves %+v, reviewed version:\n%s", change, left, reviewed)
		}
		for j := range want {
			if left[j].Kind != want[j].Kind || left[j].Old != want[j].Old || left[j].New != want[j].New {
				t.Fatalf("reviewing %+v leaves %+v, not %+v", change, left, want)
			}
		}
	}
}

func TestApplyingOneHunksChangesLeavesOnlyTheOtherHunksToReview(t *testing.T) {
	shown := strings.NewReplacer(
		"Keep the plan apart\nfrom the status.", "Keep the plan apart\nfrom the status file.",
		"- First\n", "- First\n- Between\n- And another\n",
		"- [x] Name of the file\n", "",
	).Replace(reviewedPlan)
	hunks := CompareLines(selectable(reviewedPlan), selectable(shown)).Hunks()
	if len(hunks) != 3 || len(hunks[1]) != 2 {
		t.Fatalf("the hunks to review: %+v", hunks)
	}
	for i, hunk := range hunks {
		reviewed := reviewedPlan
		for _, change := range hunk {
			reviewed = WithLineChangeApplied(reviewed, shown, change)
		}
		left := CompareLines(selectable(reviewed), selectable(shown)).Hunks()
		if want := append(append([][]LineChange{}, hunks[:i]...), hunks[i+1:]...); !reflect.DeepEqual(left, want) {
			t.Fatalf("reviewing %+v leaves %+v, reviewed version:\n%s", hunk, left, reviewed)
		}
	}
}
