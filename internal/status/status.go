// Package status reads a session's status file, as docs/status-format.md describes.
package status

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"
)

type Step struct {
	State    string
	Text     string
	Substeps []Step
}

func (s Step) IsCurrent() bool { return s.State == ">" || s.State == "~" }

type Question struct {
	Text    string
	Options []string
}

type Status struct {
	Goal []string
	// Each item under Waiting on you: a question at the start of its line, or an option, indented.
	WaitingOnYou []string
	Steps        []Step
	// Items under Waiting on you that only said nothing waits, left out of it.
	NothingWaitsLines []string
}

var (
	stepPattern = regexp.MustCompile(`^(\s*)- \[([x>~ ])\] (.*)$`)
	// An item under Waiting on you that only says nothing waits, such as "Nothing at the moment",
	// which the rules say to leave out: it is no question, though agents write it.
	nothingWaitsPattern = regexp.MustCompile(`(?i)^(?:\(?(nothing|none|n/?a|no (questions?|blockers?|input|decisions?|action)( needed| required)?)` +
		`( (at the moment|right now|for now|yet|so far|currently|at this time|pending|needed|required|waiting|to do|from you))*\)?[.!]?|[-—–]+)$`)
)

func Parse(text string) Status {
	var status Status
	section := ""
	for _, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		step := stepPattern.FindStringSubmatch(line)
		trimmed := strings.TrimLeftFunc(line, unicode.IsSpace)
		switch {
		case strings.HasPrefix(line, "#"):
			section = strings.ToLower(strings.TrimSpace(strings.TrimLeft(line, "# ")))
		case step != nil && section == "steps":
			added := Step{State: step[2], Text: step[3]}
			if step[1] != "" && len(status.Steps) > 0 {
				last := &status.Steps[len(status.Steps)-1]
				last.Substeps = append(last.Substeps, added)
			} else {
				status.Steps = append(status.Steps, added)
			}
		case section == "waiting on you" && strings.HasPrefix(trimmed, "- "):
			indent := ""
			if trimmed != line {
				indent = "  "
			}
			status.WaitingOnYou = append(status.WaitingOnYou, indent+trimmed[2:])
		case section == "waiting on you" && strings.TrimSpace(line) != "" && len(status.WaitingOnYou) > 0:
			// A line that is not an item, such as a wrapped question, continues the item above.
			status.WaitingOnYou[len(status.WaitingOnYou)-1] += " " + strings.TrimSpace(line)
		case section == "goal" && strings.TrimSpace(line) != "":
			status.Goal = append(status.Goal, strings.TrimSpace(line))
		}
	}
	var questionsOnly []string
	dropping := false
	for _, item := range status.WaitingOnYou {
		if !isOption(item) {
			dropping = nothingWaitsPattern.MatchString(strings.TrimSpace(item))
			if dropping {
				status.NothingWaitsLines = append(status.NothingWaitsLines, strings.TrimSpace(item))
			}
		}
		if !dropping {
			questionsOnly = append(questionsOnly, item)
		}
	}
	status.WaitingOnYou = questionsOnly
	return status
}

func isOption(item string) bool {
	return item != "" && unicode.IsSpace(rune(item[0]))
}

// Questions are the Waiting on you questions, each with the options indented under it.
func (s Status) Questions() []Question {
	var found []Question
	for _, item := range s.WaitingOnYou {
		if isOption(item) && len(found) > 0 {
			found[len(found)-1].Options = append(found[len(found)-1].Options, strings.TrimSpace(item))
		} else {
			found = append(found, Question{Text: strings.TrimSpace(item)})
		}
	}
	return found
}

func (s Status) CurrentSteps() []Step {
	var current []Step
	for _, step := range s.Steps {
		if step.IsCurrent() {
			current = append(current, step)
		}
	}
	return current
}

// StepContradiction says how a top-level step contradicts its substeps, or is empty.
func StepContradiction(step Step) string {
	if len(step.Substeps) == 0 {
		return ""
	}
	allDone, anyCurrent := true, false
	for _, sub := range step.Substeps {
		allDone = allDone && sub.State == "x"
		anyCurrent = anyCurrent || sub.IsCurrent()
	}
	if step.State != "x" && allDone {
		return fmt.Sprintf("`%s` is not [x] although all its substeps are [x]", step.Text)
	}
	if step.State == "x" && anyCurrent {
		return fmt.Sprintf("`%s` is [x] while a substep is still [>] or [~]", step.Text)
	}
	return ""
}

// Contradictions are what make the steps contradict themselves, one line each.
func (s Status) Contradictions() []string {
	var found []string
	if current := s.CurrentSteps(); len(current) > 1 {
		quoted := make([]string, len(current))
		for i, step := range current {
			quoted[i] = "`" + step.Text + "`"
		}
		found = append(found, fmt.Sprintf("%d top-level steps are [>] or [~]: %s", len(current), strings.Join(quoted, "; ")))
	}
	for _, step := range s.Steps {
		if contradiction := StepContradiction(step); contradiction != "" {
			found = append(found, contradiction)
		}
	}
	return found
}

// Progress is the top-level steps done out of the total, and the current step with its current substeps.
func (s Status) Progress() string {
	done := 0
	var current []string
	for _, step := range s.Steps {
		if step.State == "x" {
			done++
		}
		if step.IsCurrent() {
			current = append(current, step.Text)
			for _, sub := range step.Substeps {
				if sub.IsCurrent() {
					current = append(current, sub.Text)
				}
			}
		}
	}
	line := strings.Join(current, " › ")
	if line == "" {
		line = "no step in progress"
	}
	return fmt.Sprintf("%d/%d ◼ %s", done, len(s.Steps), line)
}
