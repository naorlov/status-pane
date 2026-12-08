// Package answers reads the answers the agent writes to questions asked in the pane, and keeps
// which of them the user has dismissed.
package answers

import (
	"os"
	"slices"
	"strings"

	"pitwall/internal/state"
)

// Answer is one question, as the agent put it in a ## line, and the Markdown under it.
type Answer struct {
	Question string
	Text     string
}

// Heading is the answer's ## line, by which the plan renderer folds it.
func (a Answer) Heading() string { return "## " + a.Question }

// File is where the agent writes a session's answers, beside its status file.
func File(statusFile string) string { return state.WithSuffix(statusFile, ".answers.md") }

// DismissedFile is where the pane keeps the questions of the answers dismissed, one a line.
func DismissedFile(statusFile string) string {
	return state.WithSuffix(statusFile, ".answers.dismissed")
}

// Read is the session's answers, oldest first, as the agent wrote them; a ## line inside a code
// block starts none.
func Read(statusFile string) []Answer {
	text, err := os.ReadFile(File(statusFile))
	if err != nil {
		return nil
	}
	var found []Answer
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
			found = append(found, Answer{Question: strings.TrimSpace(question)})
			continue
		}
		body = append(body, line)
	}
	flush()
	return found
}

// DismissedQuestions are the questions of the answers the user has dismissed.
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

// SetDismissed dismisses the answer to question, or brings it back.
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

// NotDismissedNewestFirst are the answers not yet dismissed, newest first.
func NotDismissedNewestFirst(all []Answer, dismissed map[string]bool) []Answer {
	var notDismissed []Answer
	for _, answer := range slices.Backward(all) {
		if !dismissed[answer.Question] {
			notDismissed = append(notDismissed, answer)
		}
	}
	return notDismissed
}

// Document is the answers as one Markdown document, newest first.
func Document(all []Answer) string {
	var parts []string
	for _, answer := range slices.Backward(all) {
		parts = append(parts, answer.Heading()+"\n\n"+answer.Text)
	}
	return strings.Join(parts, "\n\n") + "\n"
}
