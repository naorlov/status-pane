package ui

import (
	"cmp"
	"image"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"pitwall/internal/agents"
	"pitwall/internal/changes"
	"pitwall/internal/childterm"
	"pitwall/internal/hooks"
	"pitwall/internal/state"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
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

// ClaudeWaitingItem is the item under Waiting on you while the Claude the pane started waits for a key.
const ClaudeWaitingItem = "Claude waits for a key in the Claude tab: Ctrl+T shows it"

// claudeWaiting is whether the Claude the pane started has a question or a permission prompt up,
// waiting for a key: Claude Code's record of its process says so.
func (m *Model) claudeWaiting() bool {
	return m.claude != nil && m.agent.State() == agents.StateWaiting
}

// keysGoToClaude is whether keys go to Claude rather than the pane: in the Claude tab, while Claude
// waits for a key or after Ctrl+K.
func (m *Model) keysGoToClaude() bool {
	return m.claude != nil && m.tab == "Claude" && (m.keysHandedToClaude || m.claudeWaiting())
}

// paneKeepsKey is whether a key stays with the pane while keys go to Claude: Ctrl+K, and while Claude
// only waits for a key, Ctrl+T to move on to another tab.
func (m *Model) paneKeepsKey(key string) bool {
	return key == "ctrl+k" || !m.keysHandedToClaude && (key == "ctrl+t" || key == "ctrl+shift+t")
}

// claudeNotice is what the top line says about the Claude the pane started, or "".
func (m *Model) claudeNotice() string {
	switch {
	case m.ctrlCPressed:
		return "Ctrl+C again ends Claude"
	case m.keysGoToClaude() && m.keysHandedToClaude:
		return "Keys go to Claude: Ctrl+K gives them back"
	case m.keysGoToClaude():
		return "Claude waits for a key: keys go to it"
	case m.claudeWaiting():
		return "Claude waits for a key: Ctrl+T shows it"
	}
	return ""
}

// typeQueuedRequests types the requests queued in the inbox into Claude's own input, as one pasted
// message, with what the inbox's other ways of delivering them add, and sends them. Claude Code queues
// a message typed while it works, so only a dialog holding the keys, or the user typing to Claude,
// holds them back.
func (m *Model) typeQueuedRequests() {
	if m.claude == nil || m.keysHandedToClaude {
		return
	}
	if claudeState := m.agent.State(); claudeState != agents.StateBusy && claudeState != agents.StateIdle {
		return
	}
	if m.unsentRequests != nil {
		m.sendPastedRequests()
		return
	}
	if queued := state.TakeInbox(m.path); queued != "" {
		m.claude.Paste(hooks.InboxHeader + "\n" + queued + "\n" + hooks.RequestInstructions)
		m.unsentRequests = &unsentRequests{pastedAt: m.now()}
	}
}

// Claude Code drops an Enter that comes while it is still taking in a paste, so Enter waits until the
// paste shows in its input, and is pressed again while the requests stay there.
const (
	pasteShowTimeout    = 2 * time.Second
	enterRepeatInterval = time.Second
	enterPressesAtMost  = 3
)

type unsentRequests struct {
	pastedAt, pressedAt time.Time
	presses             int
}

func (m *Model) sendPastedRequests() {
	r := m.unsentRequests
	shown := claudeInputShowsRequests(m.claude)
	switch {
	case r.presses > 0 && !shown || r.presses >= enterPressesAtMost:
		m.unsentRequests = nil
		return
	case r.presses == 0 && !shown && m.now().Sub(r.pastedAt) < pasteShowTimeout:
		return
	case r.presses > 0 && m.now().Sub(r.pressedAt) < enterRepeatInterval:
		return
	}
	m.claude.SendKey(uv.KeyPressEvent{Code: uv.KeyEnter})
	r.presses++
	r.pressedAt = m.now()
}

// claudeInputShowsRequests is whether Claude's input, its last row starting ❯, holds pasted requests:
// their first line, or the placeholder Claude Code puts in place of a long paste.
func claudeInputShowsRequests(claude *childterm.Child) bool {
	width, height := claude.Size()
	for y := height - 1; y >= 0; y-- {
		var row strings.Builder
		for x := range width {
			if c := claude.CellAt(x, y); c != nil {
				row.WriteString(c.Content)
			}
		}
		input, isInput := strings.CutPrefix(strings.TrimSpace(row.String()), "❯")
		if isInput {
			input = strings.TrimSpace(input)
			return input != "" && (strings.HasPrefix(hooks.InboxHeader, input) || strings.HasPrefix(input, "[Pasted text"))
		}
	}
	return false
}

// claudeSize is the size of Claude's terminal inside a border rows high and the pane's width wide.
func (m *Model) claudeSize(rows int) (width, height int) {
	return max(m.width-2, 1), max(rows-2, 1)
}

// typeToClaude types text into Claude's own input, key by key as a user would, and sends it.
func (m *Model) typeToClaude(text string) {
	if m.claude != nil {
		for _, r := range text {
			m.claude.SendKey(uv.KeyPressEvent{Code: r, Text: string(r)})
		}
		m.claude.SendKey(uv.KeyPressEvent{Code: uv.KeyEnter})
	}
}

// drawClaude draws Claude's screen in a border in rows of the frame from top, giving its terminal
// the size inside the border.
func (m *Model) drawClaude(f *frame, top, rows int) {
	width, height := m.claudeSize(rows)
	f.claudeHeight = height
	f.claudeScreen = image.Rect(1, top+1, 1+width, top+1+height)
	m.claudeSized = true
	m.claude.Resize(width, height)
	f.screen.AddStr(top, 0, "╭"+strings.Repeat("─", width)+"╮", Dim)
	if path := changes.TildePath(m.sessionReader.LatestCwd); path != "" {
		room := width - 4
		if overflow := DisplayWidth(path) - room; overflow > 0 {
			path = ansi.TruncateLeft(path, overflow+1, "…")
		}
		f.screen.AddNStr(top, 2, " "+path+" ", width-2, Dim)
	}
	for y := range height {
		f.screen.AddStr(top+1+y, 0, "│", Dim)
		f.screen.AddStr(top+1+y, width+1, "│", Dim)
	}
	f.screen.AddStr(top+1+height, 0, "╰"+strings.Repeat("─", width)+"╯", Dim)
	back := m.claude.ScrollOffset()
	if back > 0 {
		f.screen.AddNStr(top+1+height, 2, " ↑ "+strconv.Itoa(back)+" lines ", width-2, Dim)
	}
	for y := range height {
		for x := 0; x < width; x++ {
			c := m.claude.ViewCellAt(x, y, back)
			if c == nil || c.Width == 0 {
				continue
			}
			sgr := ""
			if !c.Style.IsZero() {
				sgr = c.Style.String()
			}
			f.screen.SetCell(top+1+y, 1+x, cmp.Or(c.Content, " "), c.Width, sgr)
			f.screen.SetLink(top+1+y, 1+x, c.Width, c.Link.URL)
			x += c.Width - 1
		}
	}
}
