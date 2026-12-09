// Package state is where each session's files live: its status, plans, drafts and inbox, under the
// state dir, shared by every agent.
package state

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

func Dir() string {
	base := os.Getenv("XDG_STATE_HOME")
	if base == "" {
		home, _ := os.UserHomeDir()
		base = filepath.Join(home, ".local", "state")
	}
	return filepath.Join(base, "pitwall")
}

// StatusFile is a session's status file; its other files share its name, with another suffix.
func StatusFile(sessionID string) string {
	return filepath.Join(Dir(), sessionID+".md")
}

// WithSuffix is a session's file beside its status file: suffix ".inbox" gives <id>.inbox.
func WithSuffix(statusFile, suffix string) string {
	return strings.TrimSuffix(statusFile, ".md") + suffix
}

// TakeInbox takes the requests queued in the pane, records them as delivered and empties the inbox.
func TakeInbox(statusFile string) string {
	inbox := WithSuffix(statusFile, ".inbox")
	taken := inbox + ".taken"
	if err := os.Rename(inbox, taken); err != nil {
		return ""
	}
	queued, _ := os.ReadFile(taken)
	if delivered, err := os.OpenFile(WithSuffix(statusFile, ".delivered"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
		delivered.Write(queued)
		delivered.Close()
	}
	os.Remove(taken)
	return strings.TrimSpace(string(queued))
}

// PanePastesRequestsVariable, set to 1, tells a Claude Code pitwall started itself, and its hooks, that
// the pane types the user's requests into its input: nothing else is to take them from the inbox.
const PanePastesRequestsVariable = "PITWALL_PANE_PASTES_REQUESTS"

func PanePastesRequests() bool { return os.Getenv(PanePastesRequestsVariable) == "1" }

// WaiterRunning is whether pitwall-inbox-wait runs for the session, to wake it with a request.
func WaiterRunning(statusFile string) bool {
	text, err := os.ReadFile(WithSuffix(statusFile, ".waiter.pid"))
	if err != nil {
		return false
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(text)))
	return err == nil && pid > 0 && syscall.Kill(pid, 0) == nil
}

func Exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
