package ui

import (
	"strings"

	"pitwall/internal/answers"
)

// toggleAnswerDismissed dismisses the answer selected in the Answers tab, or brings it back; anywhere
// else, it dismisses the newest answer not yet dismissed.
func (m *Model) toggleAnswerDismissed() {
	f := &m.frame
	if m.tab == "Answers" && f.selecting {
		if answer, ok := m.selectedAnswer(); ok {
			answers.SetDismissed(m.path, answer.Question, !f.dismissedQuestions[answer.Question])
			// Dismissed, it folds; brought back, it opens, whatever ← or → did to it before.
			delete(m.unfoldedDismissedAnswers, answer.Heading())
			delete(m.foldedSections, answer.Heading())
			// Folded or opened, the answer keeps the selection on its question.
			m.pendingSelectedLine, m.scrollToSelection = answer.Heading(), true
		}
		return
	}
	if notDismissed := answers.NotDismissedNewestFirst(f.answers, f.dismissedQuestions); len(notDismissed) > 0 {
		answers.SetDismissed(m.path, notDismissed[0].Question, true)
	}
}

// selectedAnswer is the answer the selected line of the Answers tab is in.
func (m *Model) selectedAnswer() (answers.Answer, bool) {
	f := &m.frame
	items := f.plan.SelectableLines
	for i := min(m.selected, len(items)-1); i >= 0; i-- {
		question, ok := strings.CutPrefix(items[i], "## ")
		if !ok {
			continue
		}
		for _, answer := range f.answers {
			if answer.Question == strings.TrimSpace(question) {
				return answer, true
			}
		}
	}
	return answers.Answer{}, false
}
