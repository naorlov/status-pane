package ui

import (
	"os"
	"time"

	"pitwall/internal/plans"
	"pitwall/internal/rounds"
)

// queuePlanComment keeps a comment on the plan under review, as the Plan tab shows it, as a round for
// the pane to hand over in its turn, and says whether it did.
func (m *Model) queuePlanComment(sent string) bool {
	f := &m.frame
	if m.tab != "Plan" || f.document == nil || !f.planUnderReview || f.shownPlanFile != f.planFile || m.thoughtsShownFor != "" {
		return false
	}
	block := commentedBlock(sent, f.plan.SelectableLines)
	if block == "" {
		return false
	}
	r := rounds.Read(f.planFile)
	r.Queue(sent, block, rounds.Answered(m.path), m.now())
	return r.Write(f.planFile) == nil
}

// commentedBlock is the plan line the first @N of a request names that is one of items, by its full text.
func commentedBlock(sent string, items []string) string {
	for _, match := range expandedReferencePattern.FindAllStringSubmatch(sent, -1) {
		for _, item := range items {
			if match[2] == item || match[2] == plans.ShortQuote(item) {
				return item
			}
		}
	}
	return ""
}

// handOverPlanComments hands the agent the next comment on the plan under review once it has marked
// the last one answered, keeping the plan's text at each, and gives the plan's rounds.
func (m *Model) handOverPlanComments(planFile string) rounds.Rounds {
	r := rounds.Read(planFile)
	if len(r.Rounds) == 0 {
		return r
	}
	text, err := os.ReadFile(planFile)
	if err != nil {
		return r
	}
	next, changed := r.Advance(string(text), rounds.Answered(m.path), m.now())
	if changed && r.Write(planFile) == nil && next != nil {
		appendLine(m.line.Inbox, rounds.Request(*next))
	}
	return r
}

// handOverWaitingPlanComments hands the agent, at once, the comments on the plan under review it
// hasn't had yet: it is being decided, after which none is handed over.
func (m *Model) handOverWaitingPlanComments(planFile string) {
	r := rounds.Read(planFile)
	text, err := os.ReadFile(planFile)
	if len(r.Waiting()) == 0 || err != nil {
		return
	}
	now := m.now()
	for i := range r.Rounds {
		if round := &r.Rounds[i]; round.Waiting() {
			start := string(text)
			round.Start, round.HandedOver = &start, now
			appendLine(m.line.Inbox, rounds.Request(*round))
		}
	}
	r.Write(planFile)
}

// movePlan moves the plan under review to where a decided plan is kept, with its rounds, and touches
// it, as the newest decided.
func movePlan(planFile, decided string) {
	os.Rename(planFile, decided)
	now := time.Now()
	os.Chtimes(decided, now, now)
	os.Rename(plans.RoundsFile(planFile), plans.RoundsFile(decided))
}

// planBlocks are a plan's blocks: the lines the plan view selects, which a comment names.
func planBlocks(text string) []string {
	return RenderPlan(text, nil, PlanRenderOptions{}).SelectableLines
}

// comparePlans finds the blocks added, removed and changed from one version of a plan to another.
func comparePlans(old, new string) rounds.Comparison {
	return rounds.Compare(planBlocks(old), planBlocks(new))
}
