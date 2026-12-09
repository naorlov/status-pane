package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"pitwall/internal/later"
	"pitwall/internal/plans"
	"pitwall/internal/rounds"
)

// stashPlan sets the plan under review aside, whole, in the Later list: an idea naming it, whether its
// review was done and the note, with a folder beside it holding the plan, its thoughts and its rounds.
func (m *Model) stashPlan(note, typed string) {
	f := &m.frame
	if f.ideasDir == "" {
		m.textBox = &TextBox{"Can't stash the plan", []string{"The session's repo isn't known yet."}}
		return
	}
	text, err := os.ReadFile(f.planFile)
	if err != nil {
		return
	}
	kind := "not reviewed"
	if m.planIsReviewed(string(text)) {
		kind = "reviewed"
	}
	ideaText := "Plan: " + plans.Title(f.planFile) + " · " + kind + "\n"
	if note != "" {
		ideaText += note + "\n"
	}
	idea, err := later.AddIdea(f.ideasDir, ideaText)
	if err != nil {
		return
	}
	folder := later.StashedPlanDir(idea)
	if err := os.Mkdir(folder, 0o755); err != nil {
		return
	}
	stashed := filepath.Join(folder, later.StashedPlanFile)
	os.Rename(f.planFile, stashed)
	os.Rename(plans.RoundsFile(f.planFile), plans.RoundsFile(stashed))
	if thoughts := plans.ThoughtsFile(f.planFile); fileExists(thoughts) {
		os.Rename(thoughts, filepath.Join(folder, later.StashedThoughtsFile))
		os.Remove(later.DraftIdeaNamePath(thoughts))
	}
	m.tab, m.chosenPlan, m.ideaToShow = "Later", "", idea
	m.line.Send(fmt.Sprintf("The plan is set aside for later: stop work on it and don't implement it. It is in the Later list, at %s.", idea), typed)
}

// planIsReviewed is whether every comment on the plan under review is answered, counting marks
// the pane hasn't taken yet, and no line is left changed since the reviewed version.
func (m *Model) planIsReviewed(planText string) bool {
	r := rounds.Read(m.frame.planFile)
	answered := rounds.AnsweredNumbers(m.path)
	for i := range r.Rounds {
		if round := &r.Rounds[i]; round.Answering() && answered[round.Number] {
			round.PlanAfter = &planText
		}
	}
	return r.AllAnswered() && r.Reviewed != nil && len(comparePlans(r.Reviewed.Text, planText).Changes) == 0
}

// unstashPlan makes the plan stashed as the idea the plan under review again, its thoughts and
// comments with it; false when the idea isn't a stashed plan.
func (m *Model) unstashPlan(idea string) bool {
	f := &m.frame
	folder := later.StashedPlanDir(idea)
	stashed := filepath.Join(folder, later.StashedPlanFile)
	if !fileExists(stashed) {
		return false
	}
	if fileExists(f.planFile) {
		m.textBox = &TextBox{"Another plan is under review", []string{"Approve, reject or stash it first; the stashed plan stays in the Later list."}}
		return true
	}
	ideaText, _ := os.ReadFile(idea)
	firstLine, _, _ := strings.Cut(string(ideaText), "\n")
	r := rounds.Read(stashed)
	r.RenumberUnansweredForReview(rounds.AnsweredNumbers(m.path))
	if planText, err := os.ReadFile(stashed); err == nil && strings.HasSuffix(strings.TrimSpace(firstLine), "· reviewed") {
		r.Reviewed = &rounds.PlanVersion{Text: string(planText), Time: m.now()}
	}
	if thoughts := filepath.Join(folder, later.StashedThoughtsFile); fileExists(thoughts) {
		os.Rename(thoughts, plans.ThoughtsFile(f.planFile))
	}
	if len(r.Rounds) > 0 || r.Reviewed != nil {
		r.Write(f.planFile)
	}
	os.Remove(plans.RoundsFile(stashed))
	if os.Rename(stashed, f.planFile) != nil {
		return true
	}
	os.Remove(folder)
	os.Remove(idea)
	appendLine(m.line.Inbox, fmt.Sprintf("The plan is under review again, in %s: answer comments on it as usual, and don't implement it until it is approved.", f.planFile))
	m.tab, m.planListFocused, m.chosenPlan = "Plan", false, f.planFile
	m.selected, m.scroll, m.scrollToSelection = 0, 0, true
	return true
}
