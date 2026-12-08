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
			answers.SetDismissed(m.path, answer.Question, !f.dismissedAnswers[answer.Question])
			// Folded or opened, the answer keeps the selection on its question.
			m.pendingSelectedLine, m.scrollToSelection = answer.Heading(), true
		}
		return
	}
	if waiting := answers.NotDismissed(f.answers, f.dismissedAnswers); len(waiting) > 0 {
		answers.SetDismissed(m.path, waiting[0].Question, true)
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
