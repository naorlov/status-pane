package status

import (
	"os"
	"path/filepath"
	"strings"
)

// AgentFile is the file the subagent named agent owns, beside the session's status file:
// <session id>.agents/<agent>.md, in the status file's format.
func AgentFile(statusFile, agent string) string {
	return filepath.Join(strings.TrimSuffix(statusFile, ".md")+".agents", agent+".md")
}

// ReadAgentFiles fills each step handed over to a subagent from the subagent's file, when it has
// one with steps: they become the step's substeps, and the step's state follows them.
func (s *Status) ReadAgentFiles(statusFile string) {
	for i := range s.Steps {
		step := &s.Steps[i]
		if !step.IsHandedOver() {
			continue
		}
		path := AgentFile(statusFile, step.Agent)
		info, err := os.Stat(path)
		if err != nil {
			continue
		}
		text, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		step.AgentWrote = info.ModTime()
		if agentSteps := Parse(string(text)).Steps; len(agentSteps) > 0 {
			step.Substeps, step.State = agentSteps, stateFollowing(agentSteps)
		}
	}
}

// stateFollowing is the state of a step whose substeps are steps: in progress while one is, paused
// while one is, done once all are, planned otherwise.
func stateFollowing(steps []Step) string {
	allDone := true
	for _, state := range []string{">", "~"} {
		for _, step := range steps {
			if step.State == state {
				return state
			}
		}
	}
	for _, step := range steps {
		allDone = allDone && step.State == "x"
	}
	if allDone {
		return "x"
	}
	return " "
}
