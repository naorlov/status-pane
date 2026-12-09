package main

import (
	"crypto/rand"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"pitwall/internal/agents"
	"pitwall/internal/childterm"
	"pitwall/internal/state"
	"pitwall/internal/ui"
)

// startedClaudePrompt tells a Claude Code pitwall started that the pane is already there, and that its
// requests are typed into the session's input rather than queued for pitwall inbox-wait.
const startedClaudePrompt = "The user watches this session's live status in the pitwall pane that started it; do not open another. " +
	"Keep the status file updated as the Live session status section of ~/.claude/CLAUDE.md describes, starting with your first reply. " +
	"The pane types the user's requests into this session's input, so pitwall inbox-wait isn't needed."

// startClaude starts program, Claude Code, in dir in a pseudo-terminal: on a new session, or on the
// last one of the directory when resuming. It returns the session it was started on.
func startClaude(program, dir string, resume bool) (*childterm.Child, string, error) {
	sessionID := newSessionID()
	args := []string{"--session-id", sessionID}
	if resume {
		if sessionID = agents.LastClaudeSessionIn(dir); sessionID == "" {
			return nil, "", fmt.Errorf("no Claude Code session to resume in %s", dir)
		}
		args = []string{"--resume", sessionID}
	}
	cmd := exec.Command(program, append(args, "--append-system-prompt", startedClaudePrompt)...)
	cmd.Dir = dir
	// Claude runs in no pane of Rex or tmux, so it mustn't open one beside itself there.
	for _, variable := range os.Environ() {
		name, _, _ := strings.Cut(variable, "=")
		if name != "REX_BLOCK" && name != "TMUX" && name != "TMUX_PANE" && name != "TERM" {
			cmd.Env = append(cmd.Env, variable)
		}
	}
	cmd.Env = append(cmd.Env, "TERM=xterm-256color", state.PanePastesRequestsVariable+"=1")
	child, err := childterm.Start(cmd, 80, 24)
	if err != nil {
		return nil, "", err
	}
	return child, sessionID, nil
}

func newSessionID() string {
	var b [16]byte
	rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// adoptedClaude is the Claude the pane started before it restarted on new code, and the status file
// it followed, handed over in the environment; nil when there is none.
func adoptedClaude() (*childterm.Child, string, error) {
	handedOver := os.Getenv(ui.HandedOverClaudeVariable)
	if handedOver == "" {
		return nil, "", nil
	}
	os.Unsetenv(ui.HandedOverClaudeVariable)
	var fd uintptr
	var pid int
	var path string
	if _, err := fmt.Sscanf(handedOver, "%d %d %s", &fd, &pid, &path); err != nil {
		return nil, "", fmt.Errorf("the Claude handed over in %s=%q: %w", ui.HandedOverClaudeVariable, handedOver, err)
	}
	child, err := childterm.Adopt(fd, pid, 80, 24)
	return child, path, err
}
