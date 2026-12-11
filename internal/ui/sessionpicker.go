package ui

import (
	"fmt"
	"strings"
	"time"

	"pitwall/internal/sessionlist"
)

// sessionPicker is the list /sessions opens over the tab: the past sessions of the directory, to take
// one up in the agent's place.
type sessionPicker struct {
	sessions []sessionlist.Session
	choice   int
	// current is the session the pane shows, which can't be picked.
	current string
	// cannotSwitchAgent is a pane following an agent it didn't start, which it can't replace.
	cannotSwitchAgent bool
}

func (m *Model) openSessionPicker() {
	m.sessionPicker = &sessionPicker{
		sessions:          sessionlist.In(m.workingDirectory(), false),
		current:           m.sessionID(),
		cannotSwitchAgent: m.claude == nil || m.StartAgent == nil,
	}
}

// pressInSessionPicker handles the keys the list takes, and says whether it took the key.
func (m *Model) pressInSessionPicker(key Key) bool {
	p := m.sessionPicker
	switch {
	case key.Is("up", "down"):
		p.choice = min(max(p.choice+direction(key), 0), max(len(p.sessions)-1, 0))
	case key.Is("esc"):
		m.sessionPicker = nil
	case key.IsEnter():
		if p.cannotSwitchAgent || len(p.sessions) == 0 || p.sessions[p.choice].ID == p.current {
			return true
		}
		picked := p.sessions[p.choice]
		m.sessionPicker = nil
		m.askToSwitchAgent(agentSwitch{agent: picked.Agent, resumeSessionID: picked.ID, live: picked.Live})
	default:
		return false
	}
	return true
}

// Rows are the sessions in a box width wide and at most height tall, two rows each, scrolled to the
// one chosen.
func (p *sessionPicker) Rows(width, height int, now time.Time) []BoxRow {
	inner := width - 4
	hint := "↑↓ choose · Enter takes it up · Esc closes"
	if p.cannotSwitchAgent {
		hint = "Esc closes · this pane didn't start its agent, so can't swap it"
	}
	var body []BoxRow
	if len(p.sessions) == 0 {
		body = append(body, BoxRow{"No past session of this directory.", Dim})
	}
	shown := max((height-4)/2, 1)
	first := min(max(p.choice-shown+1, 0), max(len(p.sessions)-shown, 0))
	for n, session := range p.sessions[first:min(first+shown, len(p.sessions))] {
		chosen := first+n == p.choice
		mark, attr := " ", Attr(0)
		if chosen {
			mark, attr = "❯", Pair(ItemNumberColor)|Bold
		}
		tags := []string{session.Agent, sessionlist.Ago(session.LastActive, now)}
		switch {
		case session.ID == p.current:
			tags = append(tags, "this")
		case session.Live:
			tags = append(tags, "live")
		}
		right := " " + strings.Join(tags, " · ")
		title := session.Title
		if title == "" {
			title = session.ID
		}
		left := cutToWidth(mark+" "+title, inner-DisplayWidth(right))
		body = append(body, BoxRow{leftJustify(left, inner-DisplayWidth(right)) + right, attr})
		progress := ""
		if session.StepCount > 0 {
			progress = fmt.Sprintf(" %d/%d", session.StepsDone, session.StepCount)
		}
		if session.QuestionCount > 0 {
			progress += " ?"
		}
		goal := cutToWidth("  "+session.Goal, inner-DisplayWidth(progress))
		body = append(body, BoxRow{leftJustify(goal, inner-DisplayWidth(progress)) + progress, Dim})
	}
	body = append(body, BoxRow{}, BoxRow{cutToWidth(hint, inner), Dim})
	return boxRows("Sessions", body, width)
}
