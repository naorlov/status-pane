package ui

import (
	"os"
	"path/filepath"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"pitwall/internal/agents"
	"pitwall/internal/state"
	"pitwall/internal/status"
)

var Tabs = []string{"Status", "Plan", "Changes", "Later"}

const tabDivider = "  │  "

// How often the pane reads the status again with no key pressed, as curses' timeout did.
const tickInterval = 500 * time.Millisecond

type tickMsg time.Time

func tick() tea.Cmd {
	return tea.Tick(tickInterval, func(t time.Time) tea.Msg { return tickMsg(t) })
}

// Model is the pane: what it shows and how, kept between frames; the frame works out the rest.
type Model struct {
	path         string
	agent        agents.Process
	line         *InputLine
	sessionTitle *agents.SessionTitleReader
	stepTimes    *StepTimes
	title        string

	width, height int
	scroll        int
	status        *status.Status
	statusMtime   time.Time
	answerBox     *AnswerBox
	// Escape hides the answer box until the line is edited.
	answerBoxHidden bool
	openedFolds     map[string]bool
	// Per tab: select mode, where ↑↓ move a selection and typing comments on it, or input mode,
	// where the line at the bottom has the cursor.
	selectingIn map[string]bool
	// Keeps the selected line in the middle while the text scrolls under it, rather than at the edge.
	centredScrolling bool
	reviewInStatus   bool
	notifyLevel      string
	notifiedStatus   *status.Status
	notifiedState    string
	// The key of the selected line in the status, kept by its text.
	selectedKey       string
	scrollToSelection bool
	tab               string
	// Whether ↑ from the first line moved the selection up to the tabs, where ←→ pick one.
	tabsFocused   bool
	commandChoice int
	textBox       *TextBox
	opener        string
	pressedLink   *pressedLink
	pendingBell   bool
	quitting      bool
	// What the pane shows, for the binary started again in its place by /dev-update.
	reloadStateJSON    string
	planWasUnderReview bool

	frame frame
}

type pressedLink struct {
	url  string
	y, x int
}

func New(path string) *Model {
	agent := agents.NewProcess(strings.TrimSuffix(filepath.Base(path), ".md"))
	notifyLevel := os.Getenv("PITWALL_NOTIFY")
	if indexOf(NotifyLevels, notifyLevel) < 0 {
		notifyLevel = "questions"
	}
	m := &Model{
		agent:            agent,
		width:            80,
		height:           24,
		openedFolds:      map[string]bool{},
		selectingIn:      map[string]bool{"Status": os.Getenv("PITWALL_SELECTION") == "on", "Plan": true, "Changes": true, "Later": true},
		centredScrolling: os.Getenv("PITWALL_SCROLL") == "centre",
		reviewInStatus:   os.Getenv("PITWALL_REVIEW_IN_STATUS") == "on",
		notifyLevel:      notifyLevel,
		tab:              "Status",
		opener:           linkOpener(),
	}
	m.openSession(path)
	m.restore()
	return m
}

func (m *Model) sessionID() string { return strings.TrimSuffix(filepath.Base(m.path), ".md") }

// openSession shows the session whose status file is path, from the top.
func (m *Model) openSession(path string) {
	m.path = path
	_, isKimi := m.agent.(*agents.KimiProcess)
	m.line, m.sessionTitle, m.stepTimes = InputLineFor(path), &agents.SessionTitleReader{SessionID: m.sessionID(), IsKimi: isKimi}, StepTimesFor(path)
	m.scroll, m.status, m.answerBox = 0, nil, nil
	m.tab = "Status"
}

func (m *Model) Init() tea.Cmd {
	m.render()
	return tick()
}

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case tickMsg:
		m.render()
		return m, tea.Batch(tick(), m.bell())
	case tea.KeyPressMsg:
		m.press(keyOf(msg))
	case tea.PasteMsg:
		for _, r := range msg.Content {
			if r != '\n' && r != '\r' {
				m.press(Key{Name: string(r), Text: string(r)})
			}
		}
	case tea.MouseMsg:
		m.mouse(msg)
	}
	if m.quitting {
		return m, tea.Quit
	}
	m.render()
	return m, m.bell()
}

func (m *Model) bell() tea.Cmd {
	if !m.pendingBell {
		return nil
	}
	m.pendingBell = false
	return tea.Raw("\a")
}

func keyOf(msg tea.KeyPressMsg) Key {
	key := msg.Key()
	if key.Text != "" && key.Mod&(tea.ModCtrl|tea.ModAlt|tea.ModSuper) == 0 {
		return Key{Name: msg.String(), Text: key.Text}
	}
	return Key{Name: msg.String()}
}

func (m *Model) View() tea.View {
	view := tea.NewView(m.frame.screen.Render())
	view.AltScreen = true
	view.MouseMode = tea.MouseModeCellMotion
	view.WindowTitle = m.title
	if m.frame.cursorShown {
		view.Cursor = tea.NewCursor(m.frame.screen.CursorX, m.frame.screen.CursorY)
	}
	return view
}

// readStatus reads the status file again, unless an @N is being typed, which would move the @N labels.
func (m *Model) readStatus(numbered bool) {
	if numbered && m.status != nil {
		return
	}
	info, err := os.Stat(m.path)
	if err != nil {
		m.status, m.statusMtime = nil, time.Time{}
		return
	}
	text, err := os.ReadFile(m.path)
	if err != nil {
		return
	}
	parsed := status.Parse(string(text))
	m.status, m.statusMtime = &parsed, info.ModTime()
	m.stepTimes.Record(parsed, time.Now())
}

func (m *Model) pauseFile() string { return state.WithSuffix(m.path, ".pause") }

func (m *Model) pauseState() string {
	switch {
	case fileExists(m.pauseFile()):
		return "pausing"
	case fileExists(state.WithSuffix(m.path, ".paused")):
		return "paused"
	}
	return ""
}

func (m *Model) setTab(tab string) {
	m.tab = tab
	m.scroll, m.scrollToSelection = 0, true
}
