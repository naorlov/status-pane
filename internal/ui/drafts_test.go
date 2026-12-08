package ui

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestNewPlanOpensADraftInTheEditorAndAnEmptyDraftIsDroppedWhenLeft(t *testing.T) {
	p := paneWithPlan(t)
	draft := p.SessionFile(".plan.draft.1")
	p.Press("Left", "Up")
	p.WaitFor(contains("+ New plan"))
	p.Type("ignored")
	p.Press("Enter")
	p.WaitFor(contains("Draft · Ctrl+A or /ready", "Write your thoughts here"))
	if slices.ContainsFunc(p.Rows(), func(row string) bool { return strings.HasPrefix(row, "❯") }) {
		t.Fatalf("the input line shows beside the draft:\n%s", p.Text())
	}
	p.Press("Left")
	p.WaitFor(showsButNot([]string{"+ New plan"}, "✎"))
	if drafts, _ := filepath.Glob(p.SessionFile(".plan.draft.*")); len(drafts) > 0 {
		t.Fatalf("the empty draft was kept: %q", drafts)
	}
	p.Press("Enter")
	p.WaitFor(contains("Write your thoughts here"))
	p.Type("First thought")
	p.Press("Enter")
	p.WaitFor(func(string) bool { return exists(draft) })
	p.Type("* an item")
	p.WaitFor(func(string) bool { return strings.Contains(p.Read(draft), "an item") })
	if text := p.Read(draft); text != "First thought\n\n* an item\n" {
		t.Fatalf("the draft holds %q", text)
	}
	p.Press("Up", "Up", "Home")
	p.Type("My ")
	p.WaitFor(func(string) bool { return p.Read(draft) == "My First thought\n\n* an item\n" })
}

func (p *testPane) newDraft() {
	p.Type("/new-plan")
	p.Press("Enter")
	p.WaitFor(contains("Draft · Ctrl+A or /ready", "Write your thoughts here"))
}

func TestEnterContinuesAListAndOnAnEmptyItemEndsItAndTabIndentsAnItem(t *testing.T) {
	p := newParallelTestPane(t)
	p.WriteSteps(2, "")
	p.Open()
	draft := p.SessionFile(".plan.draft.1")
	p.newDraft()
	p.Type("1. one")
	p.Press("Enter")
	p.Type("two")
	p.Press("Enter", "Tab")
	p.Type("sub")
	p.Press("Enter", "BTab", "Enter", "Enter")
	p.Type("after")
	p.WaitFor(func(string) bool { return exists(draft) && strings.Contains(p.Read(draft), "after") })
	if text := p.Read(draft); text != "1. one\n2. two\n  3. sub\n\nafter\n" {
		t.Fatalf("the draft holds %q", text)
	}
}

// openDraft opens the draft second in the list of plans of a pane on the status.
func (p *testPane) openDraft() {
	p.Press("C-t")
	p.WaitFor(contains("opens a new draft"))
	p.Press("Left", "Down", "Enter")
}

func TestUpAndDownMoveTheCaretThroughAWrappedParagraphRowByRow(t *testing.T) {
	p := newParallelTestPane(t)
	p.WriteSteps(2, "")
	draft := p.SessionFile(".plan.draft.1")
	p.Write(draft, strings.Repeat("word ", 30)+"end\n")
	p.Open()
	p.openDraft()
	p.WaitFor(contains("Draft · Ctrl+A or /ready"))
	x, y := p.Cursor()
	p.Press("Up")
	if _, upY := p.Cursor(); upY != y-1 {
		t.Fatalf("Up moved the caret from row %d to %d", y, upY)
	}
	p.Press("Down")
	if downX, downY := p.Cursor(); downX != x || downY != y {
		t.Fatalf("Down moved the caret to %d, %d, not back to %d, %d", downX, downY, x, y)
	}
	p.Press("Up")
	p.Type("X")
	p.WaitFor(func(string) bool { return strings.Contains(p.Read(draft), "X") })
	// A row up from the end of the last row: on the row before, the paragraph's third.
	if text := p.Read(draft); strings.Index(text, "X") < 100 || strings.Index(text, "X") >= 150 || !strings.HasSuffix(text, "end\n") {
		t.Fatalf("X went in at %d of %q", strings.Index(text, "X"), text)
	}
}

// handToClaude hands the draft open to Claude with Ctrl+A.
func (p *testPane) handToClaude() {
	p.Press("C-a")
	p.WaitFor(contains("Hand the draft to Claude"))
	p.Press("Enter")
}

func TestReadyMovesTheDraftToPlanThoughtsAndApprovingMovesThemWithThePlan(t *testing.T) {
	p := newParallelTestPane(t)
	p.WriteSteps(2, "")
	p.Write(p.SessionFile(".plan.draft.2"), "# Cache\n\nAn idea\n")
	p.Open()
	p.openDraft()
	p.WaitFor(contains("✎ Draft · Cache"))
	p.handToClaude()
	thoughts := p.SessionFile(".plan.thoughts")
	p.inboxIs("@draft 2 ready: make a plan of it. The draft is " + thoughts + ".\n")
	if p.Read(thoughts) != "# Cache\n\nAn idea\n" || exists(p.SessionFile(".plan.draft.2")) {
		t.Fatal("the draft isn't moved to the thoughts")
	}
	p.WaitFor(contains("◌ Plan being written from · Cache", "Claude is writing a plan from these thoughts"))
	p.Write(p.SessionFile(".plan"), testPlan)
	p.WaitFor(contains("Under review · Plan"))
	p.Press("C-g")
	p.WaitFor(contains("Thoughts · Cache", "Thoughts the plan was made from"))
	p.Press("C-g")
	p.WaitFor(contains("Under review · Plan"))
	p.Press("C-a", "Enter")
	p.WaitFor(func(string) bool { return exists(p.SessionFile(".plan.1.approved")) })
	if p.Read(p.SessionFile(".plan.1.thoughts")) != "# Cache\n\nAn idea\n" || exists(thoughts) {
		t.Fatal("the thoughts didn't move with the approved plan")
	}
}

func TestReadyWhileAnotherPlanIsBeingWrittenKeepsTheDraftInPlaceAndSaysItWasHandedToClaude(t *testing.T) {
	p := newParallelTestPane(t)
	p.WriteSteps(2, "")
	queuedDraft, thoughts := p.SessionFile(".plan.draft.1"), p.SessionFile(".plan.thoughts")
	p.Write(queuedDraft, "# First\n\nFirst idea\n")
	// Drafts are listed by when they were written, and two writes in a row can share an mtime.
	if err := os.Chtimes(queuedDraft, time.Time{}, time.Now().Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	p.Write(p.SessionFile(".plan.draft.2"), "# Second\n\nSecond idea\n")
	p.Open()
	p.openDraft()
	p.WaitFor(contains("✎ Draft · Second"))
	p.handToClaude()
	p.WaitFor(func(text string) bool { return exists(thoughts) && strings.Contains(text, "Claude is writing a plan") })
	p.Press("Left", "Up", "Enter")
	p.WaitFor(contains("✎ Draft · First"))
	p.handToClaude()
	p.WaitFor(contains("Handed to Claude · another plan is still"))
	inbox := strings.Split(strings.TrimSpace(p.Read(p.SessionFile(".inbox"))), "\n")
	if last := inbox[len(inbox)-1]; last != "@draft 1 ready: make a plan of it. The draft is "+queuedDraft+"." {
		t.Fatalf("the last request is %q", last)
	}
	if p.Read(thoughts) != "# Second\n\nSecond idea\n" || !exists(queuedDraft) {
		t.Fatal("the second draft handed over replaced the first's thoughts")
	}
}

func TestBackspaceJoinsLinesAndDiscardAfterEscDeletesTheDraft(t *testing.T) {
	p := newParallelTestPane(t)
	p.WriteSteps(2, "")
	draft := p.SessionFile(".plan.draft.1")
	p.Write(draft, "One\n\nTwo\n")
	p.Open()
	p.openDraft()
	p.WaitFor(contains("Draft · Ctrl+A or /ready"))
	p.Press(slices.Repeat([]string{"BSpace"}, 5)...)
	p.WaitFor(func(string) bool { return p.Read(draft) == "One\n" })
	p.Press("Escape")
	p.WaitFor(func(string) bool {
		return slices.ContainsFunc(p.Rows(), func(row string) bool { return strings.HasPrefix(row, "❯") })
	})
	p.Type("/discard")
	p.Press("Enter")
	p.WaitFor(func(text string) bool { return !exists(draft) && strings.Contains(text, "opens a new draft") })
}

func TestSlashNewPlanOpensANewDraftFromTheStatus(t *testing.T) {
	p := newParallelTestPane(t)
	p.WriteSteps(2, "")
	p.Open()
	p.newDraft()
}

func TestStashMovesADraftIntoTheLaterListAndShowsItThere(t *testing.T) {
	p := newParallelTestPane(t)
	p.WriteSteps(2, "")
	p.Write(p.SessionFile(".plan.draft.1"), "An idea\n")
	later := p.laterDirOfSessionIn(filepath.Join(p.scratchDir, "work"))
	p.Open()
	p.openDraft()
	p.openCommandLineInDraft()
	p.Type("/stash")
	p.Press("Enter")
	p.WaitFor(func(string) bool { return len(ideaFiles(later)) == 1 })
	if stashed := ideaFiles(later)[0]; p.Read(stashed) != "An idea\n" || exists(p.SessionFile(".plan.draft.1")) {
		t.Fatal("the draft isn't moved into the Later list")
	}
	p.WaitFor(contains("• An idea", "Ctrl+A to a plan draft"))
	p.Press("C-t", "C-t")
	p.Press("Left")
	if text := p.WaitFor(contains("New plan")); strings.Contains(text, "An idea") || strings.Contains(text, "Draft 1") {
		t.Fatalf("the stashed draft is still among the plans:\n%s", text)
	}
}

func TestReadyWithAPlanUnderReviewKeepsTheDraftShownAndSaysItWasHandedToClaude(t *testing.T) {
	p := newParallelTestPane(t)
	p.WriteSteps(2, "")
	p.Write(p.SessionFile(".plan.thoughts"), "Earlier\n")
	draft := p.SessionFile(".plan.draft.2")
	p.Write(draft, "# Later\n")
	p.Open()
	p.Write(p.SessionFile(".plan"), testPlan)
	p.WaitFor(contains("Under review · Plan"))
	p.Press("Left", "Up", "Enter")
	p.WaitFor(contains("# Later"))
	p.handToClaude()
	p.inboxIs("@draft 2 ready: make a plan of it. The draft is " + draft + ".\n")
	p.WaitFor(contains("Handed to Claude · another plan is under review", "Later"))
}

func TestStashOnAPlanUnderReviewMovesItsThoughtsIntoTheLaterListAndWithdrawsThePlan(t *testing.T) {
	p := newParallelTestPane(t)
	p.WriteSteps(2, "")
	later := p.laterDirOfSessionIn(filepath.Join(p.scratchDir, "work"))
	p.Write(p.SessionFile(".plan.thoughts"), "An idea\n")
	p.Open()
	p.Write(p.SessionFile(".plan"), testPlan)
	p.WaitFor(contains("Under review · Plan"))
	p.Type("/stash")
	p.Press("Enter")
	stashed := ideaFiles(later)
	if len(stashed) != 1 {
		t.Fatalf("the Later list holds %q", stashed)
	}
	withdrawn := p.SessionFile(".plan.1.rejected")
	p.inboxIs("The plan is withdrawn: don't implement it. It is now in " + withdrawn + ", and the thoughts it was made from are in the Later list, at " + stashed[0] + ".\n")
	if p.Read(stashed[0]) != "An idea\n" || p.Read(withdrawn) != testPlan {
		t.Fatal("the thoughts or the plan weren't kept")
	}
	if exists(p.SessionFile(".plan")) || exists(p.SessionFile(".plan.thoughts")) {
		t.Fatal("the plan or its thoughts are still under review")
	}
}
