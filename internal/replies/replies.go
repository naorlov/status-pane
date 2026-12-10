// Package replies reads the replies the agent writes to questions asked in the pane, and keeps
// which of them the user has dismissed.
package replies

import (
	"os"
	"slices"
	"strings"

	"pitwall/internal/state"
)

// Reply is one question, as the agent put it in a ## line, and the Markdown under it.
type Reply struct {
	Question string
	Text     string
}

// Heading is the reply's ## line, by which the plan renderer folds it.
func (r Reply) Heading() string { return "## " + r.Question }

// File is where the agent writes a session's replies, beside its status file.
func File(statusFile string) string { return state.SessionFile(statusFile, "replies.md") }

// DismissedFile is where the pane keeps the questions of the replies dismissed, one a line.
func DismissedFile(statusFile string) string {
	return state.SessionFile(statusFile, "replies.dismissed")
}

// Read is the session's replies, oldest first, as the agent wrote them; a ## line inside a code
// block starts none.
func Read(statusFile string) []Reply {
	text, err := os.ReadFile(File(statusFile))
	if err != nil {
		return nil
	}
	var found []Reply
	var body []string
	inCode := false
	flush := func() {
		if len(found) > 0 {
			found[len(found)-1].Text = strings.Trim(strings.Join(body, "\n"), "\n")
		}
		body = nil
	}
	for _, line := range strings.Split(strings.ReplaceAll(string(text), "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			inCode = !inCode
		}
		if question, ok := strings.CutPrefix(line, "## "); ok && !inCode {
			flush()
			found = append(found, Reply{Question: strings.TrimSpace(question)})
			continue
		}
		body = append(body, line)
	}
	flush()
	return found
}

// DismissedQuestions are the questions of the replies the user has dismissed.
func DismissedQuestions(statusFile string) map[string]bool {
	dismissed := map[string]bool{}
	text, _ := os.ReadFile(DismissedFile(statusFile))
	for _, line := range strings.Split(string(text), "\n") {
		if line != "" {
			dismissed[line] = true
		}
	}
	return dismissed
}

// SetDismissed dismisses the reply to question, or brings it back.
func SetDismissed(statusFile, question string, dismissed bool) error {
	all := DismissedQuestions(statusFile)
	if all[question] == dismissed {
		return nil
	}
	if dismissed {
		all[question] = true
	} else {
		delete(all, question)
	}
	lines := make([]string, 0, len(all))
	for q := range all {
		lines = append(lines, q)
	}
	slices.Sort(lines)
	text := strings.Join(lines, "\n")
	if text != "" {
		text += "\n"
	}
	return os.WriteFile(DismissedFile(statusFile), []byte(text), 0o644)
}

// NotDismissedNewestFirst are the replies not yet dismissed, newest first.
func NotDismissedNewestFirst(all []Reply, dismissed map[string]bool) []Reply {
	var notDismissed []Reply
	for _, reply := range slices.Backward(all) {
		if !dismissed[reply.Question] {
			notDismissed = append(notDismissed, reply)
		}
	}
	return notDismissed
}

// Document is the replies as one Markdown document, newest first.
func Document(all []Reply) string {
	var parts []string
	for _, reply := range slices.Backward(all) {
		parts = append(parts, reply.Heading()+"\n\n"+reply.Text)
	}
	return strings.Join(parts, "\n\n") + "\n"
}
