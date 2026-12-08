package ui

import (
	"strings"

	"pitwall/internal/replies"
)

// toggleReplyDismissed dismisses the reply selected in the Replies tab, or brings it back; anywhere
// else, it dismisses the newest reply not yet dismissed.
func (m *Model) toggleReplyDismissed() {
	f := &m.frame
	if m.tab == "Replies" && f.selecting {
		if reply, ok := m.selectedReply(); ok {
			replies.SetDismissed(m.path, reply.Question, !f.dismissedQuestions[reply.Question])
			// Dismissed, it folds; brought back, it opens, whatever ← or → did to it before.
			delete(m.unfoldedDismissedReplies, reply.Heading())
			delete(m.foldedSections, reply.Heading())
			// Folded or opened, the reply keeps the selection on its question.
			m.pendingSelectedLine, m.scrollToSelection = reply.Heading(), true
		}
		return
	}
	if notDismissed := replies.NotDismissedNewestFirst(f.replies, f.dismissedQuestions); len(notDismissed) > 0 {
		replies.SetDismissed(m.path, notDismissed[0].Question, true)
	}
}

// selectedReply is the reply the selected line of the Replies tab is in.
func (m *Model) selectedReply() (replies.Reply, bool) {
	f := &m.frame
	items := f.plan.SelectableLines
	for i := min(m.selected, len(items)-1); i >= 0; i-- {
		question, ok := strings.CutPrefix(items[i], "## ")
		if !ok {
			continue
		}
		for _, reply := range f.replies {
			if reply.Question == strings.TrimSpace(question) {
				return reply, true
			}
		}
	}
	return replies.Reply{}, false
}
