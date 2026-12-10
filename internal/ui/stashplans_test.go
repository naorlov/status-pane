package ui

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"pitwall/internal/later"
	"pitwall/internal/rounds"
)

func (p *testPane) stashThePlan(command string) string {
	p.t.Helper()
	laterDir := p.laterDirOfSessionIn(filepath.Join(p.scratchDir, "work"))
	p.Open()
	p.WaitFor(contains("Under review · Plan"))
	p.Type(command)
	p.Press("Enter")
	p.WaitFor(func(string) bool { return len(ideaFiles(laterDir)) == 1 })
	return ideaFiles(laterDir)[0]
}

func TestStashSetsAPlanUnderReviewAsideWholeInTheLaterList(t *testing.T) {
	p := newParallelTestPane(t)
	p.WriteSteps(2, "")
	p.Write(p.SessionFile(".plan.thoughts"), "An idea\n")
	p.Write(p.SessionFile(".plan"), testPlan)
	idea := p.stashThePlan("/stash Other work first")
	if text := p.Read(idea); text != "Plan: Plan · not reviewed\nOther work first\n" {
		t.Fatalf("the idea reads %q", text)
	}
	folder := later.StashedPlanDir(idea)
	if p.Read(filepath.Join(folder, later.StashedPlanFile)) != testPlan || p.Read(filepath.Join(folder, later.StashedThoughtsFile)) != "An idea\n" {
		t.Fatal("the plan or its thoughts aren't kept with the idea")
	}
	if exists(p.SessionFile(".plan")) || exists(p.SessionFile(".plan.thoughts")) || exists(p.SessionFile(".plan.1.rejected")) {
		t.Fatal("the plan is still under review, or was rejected")
	}
	p.inboxIs("The plan `plan` is set aside for later: stop work on it and don't implement it. It is in the Later list, at " + idea + ".\n")
	p.WaitFor(contains("• Plan: Plan · not reviewed"))
}

func TestStashOnAPlanWithoutThoughtsWhoseCommentsAreAllReviewedMarksItReviewed(t *testing.T) {
	p := newParallelTestPane(t)
	p.WriteSteps(2, "")
	planFile := p.SessionFile(".plan")
	p.Write(planFile, testPlan)
	plan := testPlan
	at := time.Date(2026, 12, 9, 10, 0, 0, 0, time.Local)
	r := rounds.Rounds{
		Rounds:   []rounds.Round{{Number: 1, Comment: "@2 (\"Keep\") fine", Line: "Keep", Written: at, PlanBefore: &plan, HandedOver: at, PlanAfter: &plan, Answered: at}},
		Reviewed: &rounds.PlanVersion{Text: testPlan, Time: at},
	}
	if err := r.Write(planFile); err != nil {
		t.Fatal(err)
	}
	idea := p.stashThePlan("/stash")
	if text := p.Read(idea); text != "Plan: Plan · reviewed\n" {
		t.Fatalf("the idea reads %q", text)
	}
	if got := rounds.Read(filepath.Join(later.StashedPlanDir(idea), later.StashedPlanFile)); len(got.Rounds) != 1 || exists(rounds.File(planFile)) {
		t.Fatal("the rounds aren't moved with the plan")
	}
}

// paneWithAStashedPlan is a pane on the Later tab, whose list holds a stashed plan with thoughts and
// one comment handed over but never answered, numbered 3.
func paneWithAStashedPlan(t *testing.T, kind string) (*testPane, string) {
	p := newParallelTestPane(t)
	p.WriteSteps(2, "")
	laterDir := p.laterDirOfSessionIn(filepath.Join(p.scratchDir, "work"))
	idea := p.writeIdeas(laterDir, "Plan: Plan · "+kind+"\n")[0]
	folder := later.StashedPlanDir(idea)
	p.Write(filepath.Join(folder, later.StashedPlanFile), testPlan)
	p.Write(filepath.Join(folder, later.StashedThoughtsFile), "An idea\n")
	plan := testPlan
	at := time.Date(2026, 12, 9, 10, 0, 0, 0, time.Local)
	r := rounds.Rounds{
		Rounds: []rounds.Round{{Number: 3, Comment: "@2 (\"Keep\") why?", Line: "Keep", Written: at, PlanBefore: &plan, HandedOver: at}},
	}
	if err := r.Write(filepath.Join(folder, later.StashedPlanFile)); err != nil {
		t.Fatal(err)
	}
	// This session's agent already answered a comment numbered 3, on another plan.
	p.Write(rounds.AnsweredFile(p.StatusFile()), "3\n")
	return p, idea
}

func TestCtrlAOnAStashedPlanBringsItBackUnderReviewWithItsThoughtsAndComments(t *testing.T) {
	p, idea := paneWithAStashedPlan(t, "not reviewed")
	p.Open()
	p.openLaterTab()
	p.Press("Up")
	p.WaitFor(contains("Ctrl+A back to review"))
	p.Press("C-a")
	planFile := p.SessionFile(".plans/plan.md")
	p.WaitFor(func(string) bool { return exists(planFile) })
	if p.Read(planFile) != testPlan || p.Read(p.SessionFile(".plans/plan.thoughts")) != "An idea\n" {
		t.Fatal("the plan or its thoughts aren't back under review")
	}
	if exists(idea) || exists(later.StashedPlanDir(idea)) {
		t.Fatal("the stashed plan is still in the Later list")
	}
	p.WaitFor(contains("Under review · Plan"))
	inbox := p.Read(p.SessionFile(".inbox"))
	if !strings.HasPrefix(inbox, "The plan `plan` is under review again, in "+planFile+": answer comments on it as usual, and don't implement it until it is approved.\n") {
		t.Fatalf("the inbox holds %q", inbox)
	}
	// The comment never answered is handed over again, under a number this session hasn't used.
	if !strings.Contains(inbox, "@plan-comment plan 4: @2 (\"Keep\") why?\n") {
		t.Fatalf("the unanswered comment isn't handed over again: %q", inbox)
	}
}

func TestCtrlAOnAStashedPlanWhileAnotherIsUnderReviewPutsItUnderReviewBesideIt(t *testing.T) {
	p, idea := paneWithAStashedPlan(t, "reviewed")
	p.Write(p.SessionFile(".plans/another.md"), "# Another\n")
	p.Write(p.SessionFile(".plans/plan.md"), "# Plan\n\nTaken.\n")
	p.Open()
	p.WaitFor(contains("Taken."))
	p.Type("/later")
	p.Press("Enter")
	p.WaitFor(contains("Ctrl+A to a plan draft"))
	p.Press("Up")
	p.Press("C-a")
	planFile := p.SessionFile(".plans/plan-2.md")
	p.WaitFor(func(string) bool { return exists(planFile) })
	if p.Read(p.SessionFile(".plans/another.md")) != "# Another\n" || p.Read(p.SessionFile(".plans/plan.md")) != "# Plan\n\nTaken.\n" || exists(idea) {
		t.Fatal("a plan under review was replaced, or the stashed one is still in the Later list")
	}
	if !strings.HasPrefix(p.Read(p.SessionFile(".inbox")), "The plan `plan-2` is under review again, in "+planFile) {
		t.Fatalf("the agent was told: %q", p.Read(p.SessionFile(".inbox")))
	}
}

func TestCtrlAOnAReviewedStashedPlanBringsItBackWithNothingMarked(t *testing.T) {
	p, _ := paneWithAStashedPlan(t, "reviewed")
	p.Open()
	p.openLaterTab()
	p.Press("Up")
	p.Press("C-a")
	planFile := p.SessionFile(".plans/plan.md")
	p.WaitFor(contains("Under review · Plan"))
	if r := rounds.Read(planFile); r.Reviewed == nil || r.Reviewed.Text != testPlan {
		t.Fatalf("the plan as it is isn't the reviewed version: %+v", r.Reviewed)
	}
}
