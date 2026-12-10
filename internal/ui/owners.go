package ui

import (
	"time"

	"pitwall/internal/agents"
	"pitwall/internal/rounds"
	"pitwall/internal/state"
)

type sessionRunning struct {
	running bool
	asked   time.Time
}

// takeOverCommentsIfFree is whether this session's pane hands over the comments on the artifact whose owner
// file this is: when the session owns it, or when it waits on a comment and no session that still
// runs owns it, so that the session in which the comment was typed takes it over. An answer its
// last owner never gave is asked of the session taking over.
func (m *Model) takeOverCommentsIfFree(ownerFile string, r *rounds.Rounds) bool {
	if !state.InSessionFolder(m.path) {
		return true
	}
	owner := state.Owner(ownerFile)
	if owner == m.sessionID() {
		return true
	}
	if owner != "" && m.isRunning(owner) {
		return false
	}
	if state.SetOwner(ownerFile, m.sessionID()) != nil {
		return false
	}
	for i := range r.Rounds {
		if r.Rounds[i].Answering() {
			r.Rounds[i].PlanBefore, r.Rounds[i].HandedOver = nil, time.Time{}
		}
	}
	return true
}

// isRunning is whether the session runs, asked at most every few seconds, since it reads every
// Claude Code process's record.
func (m *Model) isRunning(sessionID string) bool {
	if known, ok := m.sessionsRunning[sessionID]; ok && m.now().Sub(known.asked) < 5*time.Second {
		return known.running
	}
	if m.sessionsRunning == nil {
		m.sessionsRunning = map[string]sessionRunning{}
	}
	running := agents.SessionRunning(sessionID)
	m.sessionsRunning[sessionID] = sessionRunning{running, m.now()}
	return running
}
