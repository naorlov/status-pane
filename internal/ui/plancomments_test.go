package ui

import (
	"strings"
	"testing"

	"pitwall/internal/rounds"
	"pitwall/internal/state"
)

// commentOn selects the plan's line down from the one selected and comments on it.
func (p *testPane) commentOn(down int, comment string) {
	for range down {
		p.Press("Down")
	}
	p.Type(comment)
	p.Press("Enter")
}

func TestPlanCommentsReachTheAgentOneAtATimeEachOnceTheLastIsMarkedAnswered(t *testing.T) {
	p := paneWithPlan(t)
	p.commentOn(2, "why apart?")
	p.commentOn(2, "yes, all")
	p.inboxIs(`@plan-comment 1: @3 ("Keep the plan apart from the status.") why apart?` + "\n")
	checkCommentUnder(t, strings.Split(p.WaitFor(contains("▶ yes, all")), "\n"), "▶ yes, all", "Keep every approved plan?")
	p.Press("C-r")
	p.Type("about the whole thing")
	p.Press("Enter")
	p.inboxIs(`@plan-comment 1: @3 ("Keep the plan apart from the status.") why apart?` + "\nabout the whole thing\n")

	state.TakeInbox(p.StatusFile())
	answered := strings.Replace(testPlan, "apart from the status.", "apart from the status, which changes too often.", 1)
	p.Write(p.SessionFile(".plan"), answered)
	p.Text()
	if exists(p.SessionFile(".inbox")) {
		t.Fatalf("the next comment is handed over before the last is marked answered: %q", p.Read(p.SessionFile(".inbox")))
	}
	p.Write(p.SessionFile(".plan.answered"), "1\n")
	p.Text()
	p.inboxIs(`@plan-comment 2: @5 ("- [ ] Keep every approved plan?") yes, all` + "\n")
	r := rounds.Read(p.SessionFile(".plan"))
	if len(r.Rounds) != 2 || *r.Rounds[0].Start != testPlan || *r.Rounds[0].Result != answered || *r.Rounds[1].Start != answered || r.Rounds[1].Result != nil {
		t.Fatalf("the rounds kept: %+v", r.Rounds)
	}
}

func TestApprovingHandsOverTheCommentsStillWaitingAndTakesTheRoundsWithThePlan(t *testing.T) {
	p := paneWithPlan(t)
	p.commentOn(2, "why apart?")
	p.commentOn(2, "yes, all")
	p.Press("C-a", "Enter")
	inbox := p.Read(p.SessionFile(".inbox"))
	if !strings.HasPrefix(inbox, `@plan-comment 1: @3 ("Keep the plan apart from the status.") why apart?`+"\n"+`@plan-comment 2: @5 ("- [ ] Keep every approved plan?") yes, all`+"\nThe plan is approved: ") {
		t.Fatalf("the inbox holds %q", inbox)
	}
	if exists(p.SessionFile(".plan.rounds.json")) || len(rounds.Read(p.SessionFile(".plan.1.approved")).Rounds) != 2 {
		t.Fatal("the rounds aren't moved to .plan.1.rounds.json with the plan")
	}
}

func TestAPlansBlocksAreTheLinesThePlanViewSelects(t *testing.T) {
	answered := strings.Replace(testPlan, "Keep the plan apart from the status.", "Keep the plan apart\nfrom the status file.", 1)
	got := comparePlans(testPlan, answered)
	if len(got.Changes) != 1 || got.Changes[0].Kind != rounds.Changed || got.Changes[0].New != "Keep the plan apart from the status file." {
		t.Fatalf("a paragraph rewrapped and changed is one block changed: %+v", got.Changes)
	}
}
