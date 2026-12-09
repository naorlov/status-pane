package ui

import (
	"path/filepath"
	"strings"

	"pitwall/internal/agents"
	"pitwall/internal/childterm"
)

// NewWithClaude is the pane for the Claude Code pitwall started itself, as child, on the session of the
// status file at path: the pane follows that process, whichever session it moves to.
func NewWithClaude(path string, child *childterm.Child) *Model {
	m := New(path)
	m.claude = child
	m.agent = agents.ClaudeProcessOf(strings.TrimSuffix(filepath.Base(path), ".md"), child.PID())
	return m
}

func (m *Model) claudeExited() bool {
	if m.claude == nil {
		return false
	}
	select {
	case <-m.claude.Exited():
		return true
	default:
		return false
	}
}

// claudeNotice is what the top line says about the Claude the pane started, or "".
func (m *Model) claudeNotice() string {
	if m.ctrlCPressed {
		return "Ctrl+C again ends Claude"
	}
	return ""
}
