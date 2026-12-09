package ui

import (
	"path/filepath"
	"strings"

	"pitwall/internal/agents"
	"pitwall/internal/childterm"
	"pitwall/internal/hooks"
	"pitwall/internal/state"

	uv "github.com/charmbracelet/ultraviolet"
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

// typeQueuedRequests types the requests queued in the inbox into Claude's own input, as one pasted
// message, with what the inbox's other ways of delivering them add. Claude Code queues a message typed
// while it works, so only a dialog holding the keys, or the user typing to Claude, holds them back.
func (m *Model) typeQueuedRequests() {
	if m.claude == nil || m.keysToClaude {
		return
	}
	if claudeState := m.agent.State(); claudeState != agents.StateBusy && claudeState != agents.StateIdle {
		return
	}
	if queued := state.TakeInbox(m.path); queued != "" {
		m.claude.Paste(hooks.InboxHeader + "\n" + queued + "\n" + hooks.RequestInstructions)
		m.claude.SendKey(uv.KeyPressEvent{Code: uv.KeyEnter})
	}
}
