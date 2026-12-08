package ui

import (
	"encoding/json"
	"math"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"

	"pitwall/internal/status"
)

var jumpPattern = regexp.MustCompile(`^@(\d+)$`)

// press handles a key, as the frame last drawn shows things.
func (m *Model) press(key Key) {
	f := &m.frame
	tab := m.tab
	// Any key but ←→ leaves the tabs, and ↓ or Enter do nothing else.
	leavingTabs := m.tabsFocused && (key.Is("down") || key.IsEnter())
	m.tabsFocused = m.tabsFocused && key.Is("left", "right")
	recent := slices.Clone(m.line.History[max(len(m.line.History)-9, 0):])
	slices.Reverse(recent)
	switch {
	case key.Is("ctrl+c"):
		m.quitting = true
	case leavingTabs:
	case m.textBox != nil && m.textBox.Title == HistoryBoxTitle && len(key.Text) == 1 && key.Text >= "1" && key.Text <= "9" && int(key.Text[0]-'0') <= len(recent):
		// A request picked from the history box goes on the line, to edit or send.
		picked := recent[key.Text[0]-'1']
		m.line.Set(picked, utf8.RuneCountInString(picked))
		m.textBox = nil
	case m.textBox != nil && !key.Is("esc"):
		m.textBox = nil
	case key.Is("ctrl+up", "ctrl+down"):
		// Ctrl+↑/↓ walk the history in either mode, since ↑↓ move the selection in select mode.
		m.line.Press(Key{Name: strings.TrimPrefix(key.Name, "ctrl+")}, f.numberedItems)
	case key.Is("esc"):
		m.escape()
	case key.Is("ctrl+o"):
		folds := map[string]bool{}
		for _, fold := range f.render.FoldKeyByLine {
			folds[fold] = true
		}
		allOpen := true
		for fold := range folds {
			allOpen = allOpen && m.openedFolds[fold]
		}
		if allOpen {
			m.openedFolds = map[string]bool{}
		} else {
			for fold := range folds {
				m.openedFolds[fold] = true
			}
		}
	case len(f.commands) > 0 && key.Is("up", "down"):
		m.commandChoice = min(max(m.commandChoice+direction(key), 0), len(f.commands)-1)
	case len(f.commands) > 0 && key.Is("tab"):
		completed := f.commands[m.commandChoice].Name + " "
		m.line.Set(completed, utf8.RuneCountInString(completed))
	case key.IsEnter() && m.commandToRun() != "":
		m.run(m.commandToRun())
	case m.tabsFocused && key.Is("left", "right"):
		m.setTab(Tabs[min(max(indexOf(Tabs, tab)+direction(key), 0), len(Tabs)-1)])
	case key.Is("up") && m.line.Draft == "" && m.answerBox == nil && f.selecting && indexOf(f.render.Selectable, m.selectedKey) <= 0:
		m.tabsFocused = true
	case key.Is("ctrl+r"):
		m.selectingIn[tab] = !f.selecting
		m.scrollToSelection = true
	case f.selecting && len(f.render.Selectable) > 0 && m.answerBox == nil && key.Is("up", "down"):
		index := max(indexOf(f.render.Selectable, m.selectedKey), 0)
		m.selectedKey = f.render.Selectable[min(max(index+direction(key), 0), len(f.render.Selectable)-1)]
		m.scrollToSelection = true
	case f.selecting && len(f.render.Selectable) > 0 && m.line.Draft == "" && key.Is("right") && strings.HasPrefix(m.selectedKey, status.FoldSelectionKey("")):
		m.selectedKey = strings.TrimPrefix(m.selectedKey, status.FoldSelectionKey(""))
		m.openedFolds[m.selectedKey] = true
	case f.selecting && len(f.render.Selectable) > 0 && m.line.Draft == "" && key.Is("left") && m.openedFolds[f.render.FoldKeyByLine[status.Marks["x"]+" "+m.selectedKey]]:
		fold := f.render.FoldKeyByLine[status.Marks["x"]+" "+m.selectedKey]
		delete(m.openedFolds, fold)
		m.selectedKey = status.FoldSelectionKey(fold)
	case f.selecting && len(f.render.Selectable) > 0 && strings.TrimSpace(m.line.Draft) == "" && key.IsEnter() && slices.Contains(f.numberedItems, m.selectedKey):
		reference := "@" + strconv.Itoa(indexOf(f.numberedItems, m.selectedKey)+1)
		if _, isQuestion := optionsOf(f.openQuestions, m.selectedKey); isQuestion {
			m.line.Set(reference+" ", utf8.RuneCountInString(reference)+1)
			m.answerBoxHidden = false
			m.answerBox = AnswerBoxAtCursor(m.line, f.numberedItems, f.openQuestions, m.answerBox)
		} else if strings.Contains(m.selectedKey, " › ") {
			m.line.Queue(reference, f.numberedItems)
		}
	case key.Is("up") && m.line.Draft == "" && len(f.queued) > 0 && !f.selecting && m.answerBox == nil && m.line.UnqueueLastRequest(f.numberedItems):
	case key.Is("ctrl+t"):
		m.setTab(Tabs[(indexOf(Tabs, tab)+1)%len(Tabs)])
	case key.Is("pgup", "pgdown"):
		page := max(1, f.bodyHeight-2)
		if key.Is("pgup") {
			page = -page
		}
		m.scroll += page
		if f.selecting && len(f.render.Selectable) > 0 {
			step := int(math.RoundToEven(float64(page*len(f.render.Selectable)) / float64(max(len(f.body), 1))))
			if step == 0 {
				step = page / abs(page)
			}
			index := max(indexOf(f.render.Selectable, m.selectedKey), 0)
			m.selectedKey = f.render.Selectable[min(max(index+step, 0), len(f.render.Selectable)-1)]
			m.scrollToSelection = true
		}
	case m.answerBox != nil && len(m.answerBox.Options) > 0 && key.Is("up", "down"):
		MoveChoice(m.line, f.numberedItems, m.answerBox, direction(key))
	case m.answerBox != nil && len(m.answerBox.Options) > 0 && m.answerBox.OptionReference == nil && key.IsEnter():
		before := strings.TrimRight(m.line.before(), " \t") + " " + m.answerBox.Options[m.answerBox.Choice]
		m.line.Draft, m.line.Cursor = before+m.line.after(), utf8.RuneCountInString(before)
		m.line.Press(key, f.numberedItems)
		m.answerBox = nil
	case key.Is("tab", "shift+tab") && len(f.openQuestions) > 0:
		d := 1
		if key.Is("shift+tab") {
			d = -1
		}
		CycleQuestionReference(m.line, f.numberedItems, f.openQuestions, d)
		m.answerBoxHidden = false
		m.answerBox = AnswerBoxAtCursor(m.line, f.numberedItems, f.openQuestions, m.answerBox)
	default:
		m.typeKey(key)
	}
}

func abs(n int) int { return max(n, -n) }

func direction(key Key) int {
	if key.Is("down", "right", "ctrl+down") {
		return 1
	}
	return -1
}

// typeKey types the key into the line: a comment on the selected item, an @N that selects one, or a request.
func (m *Model) typeKey(key Key) {
	f := &m.frame
	draft := m.line.Draft
	selectedNumber := 0
	if f.selecting {
		selectedNumber = indexOf(f.numberedItems, m.selectedKey) + 1
	}
	if selectedNumber > 0 && key.IsEnter() && strings.TrimSpace(draft) != "" && !referencePattern.MatchString(draft) && !strings.HasPrefix(draft, "/") {
		reference := "@" + strconv.Itoa(selectedNumber) + " "
		m.line.Draft, m.line.Cursor = reference+draft, m.line.Cursor+len(reference)
	}
	// In select mode an @N alone selects its item once it can name no other: a key that can't
	// continue it, or a digit after which no item has that many.
	jump := func() int {
		if found := jumpPattern.FindStringSubmatch(m.line.Draft); f.selecting && found != nil {
			n, _ := strconv.Atoi(found[1])
			return n
		}
		return 0
	}
	n := jump()
	if n > 0 && key.Printable() && !(len(key.Text) == 1 && key.Text >= "0" && key.Text <= "9") && key.Text != " " && n <= len(f.numberedItems) {
		m.selectedKey = f.numberedItems[n-1]
		m.line.Draft, m.line.Cursor = "", 0
		n = 0
	}
	if !(n > 0 && (key.IsEnter() || key.Text == " ")) {
		m.line.Press(key, f.numberedItems)
		if n = jump(); n*10 <= len(f.numberedItems) {
			n = 0
		}
	}
	if n > 0 && n <= len(f.numberedItems) {
		m.selectedKey = f.numberedItems[n-1]
		m.line.Clear()
	}
	m.scrollToSelection = m.scrollToSelection || f.selecting
	m.answerBoxHidden = m.answerBoxHidden && m.line.Draft == draft
	if !m.answerBoxHidden {
		m.answerBox = AnswerBoxAtCursor(m.line, f.numberedItems, f.openQuestions, m.answerBox)
	}
}

// escape does one thing: closes the box shown, else steps back one level.
func (m *Model) escape() {
	switch {
	case m.textBox != nil:
		m.textBox = nil
	case m.answerBox != nil:
		m.answerBox, m.answerBoxHidden = nil, true
	case m.line.Draft != "":
		m.line.Clear()
	case m.frame.selecting && m.tab == "Status":
		m.selectingIn[m.tab] = false
	case m.tab != "Status":
		m.setTab("Status")
	}
}

// commandToRun is the command Enter runs: the one chosen in the menu, else the one the line starts with.
func (m *Model) commandToRun() string {
	if len(m.frame.commands) > 0 {
		return m.frame.commands[m.commandChoice].Name
	}
	typed, _, _ := strings.Cut(m.line.Draft, " ")
	for _, command := range SlashCommands(m.frame.context) {
		if command.Name == typed {
			return command.Name
		}
	}
	return ""
}

func (m *Model) run(command string) {
	f := &m.frame
	agentName := m.agent.AgentName()
	switch command {
	case "/edit":
		m.line.Draft, m.line.Cursor = "", 0
		m.line.UnqueueLastRequest(f.numberedItems)
		return
	case "/dev-update":
		m.line.Clear()
		m.reload()
		return
	case "/select":
		m.selectingIn[m.tab] = !f.selecting
		m.scrollToSelection = true
	case "/review-in-status":
		m.reviewInStatus = !m.reviewInStatus
	case "/centre":
		m.centredScrolling, m.scrollToSelection = !m.centredScrolling, true
	case "/notify":
		m.notifyLevel = nextNotifyLevel(m.notifyLevel)
	case "/pause", "/resume":
		TogglePause(m.pauseFile(), m.line, command)
	case "/history":
		recent := slices.Clone(m.line.History[max(len(m.line.History)-9, 0):])
		slices.Reverse(recent)
		paragraphs := []string{"Nothing sent yet."}
		if len(recent) > 0 {
			paragraphs = nil
			for i, request := range recent {
				paragraphs = append(paragraphs, strconv.Itoa(i+1)+"  "+request)
			}
			paragraphs = append(paragraphs, "", "A number puts that request on the line.")
		}
		m.textBox = &TextBox{HistoryBoxTitle, paragraphs}
	case "/help", "/shortcuts":
		title, text := "Help", HelpText
		if command == "/shortcuts" {
			title, text = "Shortcuts", ShortcutsText
		}
		paragraphs := make([]string, len(text))
		for i, paragraph := range text {
			paragraphs[i] = strings.ReplaceAll(paragraph, "{agent}", agentName)
		}
		m.textBox = &TextBox{title, paragraphs}
	default:
		m.setTab(map[string]string{"/plan": "Plan", "/changes": "Changes", "/later": "Later"}[command])
		if m.tab == "" {
			m.setTab("Status")
		}
	}
	m.line.Clear()
}

// reloadState is what the pane shows, kept across /dev-update, which restarts it on its current code.
type reloadState struct {
	Tab                string          `json:"tab"`
	Scroll             int             `json:"scroll"`
	SelectingIn        map[string]bool `json:"selecting_in"`
	SelectedKey        string          `json:"selected_key"`
	CentredScrolling   bool            `json:"centred_scrolling"`
	NotifyLevel        string          `json:"notify_level"`
	ReviewInStatus     bool            `json:"review_in_status"`
	OpenedFolds        []string        `json:"opened_folds"`
	PlanWasUnderReview bool            `json:"plan_was_under_review"`
}

const reloadStateVariable = "PITWALL_RELOAD_STATE"

// reload quits, for the binary to start again in its place, with what the pane shows in the environment.
func (m *Model) reload() {
	saved := reloadState{m.tab, m.scroll, m.selectingIn, m.selectedKey, m.centredScrolling, m.notifyLevel, m.reviewInStatus, nil, m.planWasUnderReview}
	for fold := range m.openedFolds {
		saved.OpenedFolds = append(saved.OpenedFolds, fold)
	}
	data, _ := json.Marshal(saved)
	m.reloadWith = string(data)
	m.quitting = true
}

func (m *Model) restore() {
	text := os.Getenv(reloadStateVariable)
	os.Unsetenv(reloadStateVariable)
	var saved reloadState
	if text == "" || json.Unmarshal([]byte(text), &saved) != nil {
		return
	}
	m.tab, m.scroll, m.selectedKey, m.centredScrolling = saved.Tab, saved.Scroll, saved.SelectedKey, saved.CentredScrolling
	m.notifyLevel, m.reviewInStatus, m.planWasUnderReview = saved.NotifyLevel, saved.ReviewInStatus, saved.PlanWasUnderReview
	for tab, selecting := range saved.SelectingIn {
		m.selectingIn[tab] = selecting
	}
	for _, fold := range saved.OpenedFolds {
		m.openedFolds[fold] = true
	}
	if indexOf(Tabs, m.tab) < 0 {
		m.tab = "Status"
	}
	m.scrollToSelection = true
}

// Restart starts the binary again in this process, as /dev-update asked, once the program has given back the terminal.
func (m *Model) Restart() error {
	if m.reloadWith == "" {
		return nil
	}
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	os.Setenv(reloadStateVariable, m.reloadWith)
	return syscall.Exec(executable, os.Args, os.Environ())
}

func (m *Model) mouse(msg tea.MouseMsg) {
	f := &m.frame
	mouse := msg.Mouse()
	urlAt := func() string {
		for _, link := range f.links {
			if link.y == mouse.Y && link.x <= mouse.X && mouse.X < link.x+link.n {
				return link.url
			}
		}
		return ""
	}
	switch msg.(type) {
	case tea.MouseWheelMsg:
		switch mouse.Button {
		case tea.MouseWheelUp:
			m.scroll -= 3
		case tea.MouseWheelDown:
			m.scroll += 3
		}
		return
	case tea.MouseReleaseMsg:
		// A link opens on a release where it was pressed.
		if url := urlAt(); url != "" && m.opener != "" && m.pressedLink != nil && *m.pressedLink == (pressedLink{url, mouse.Y, mouse.X}) {
			openLink(m.opener, url)
		}
		m.pressedLink = nil
		return
	case tea.MouseClickMsg:
		if mouse.Button != tea.MouseLeft {
			return
		}
		if url := urlAt(); url != "" && m.opener != "" {
			m.pressedLink = &pressedLink{url, mouse.Y, mouse.X}
			return
		}
	default:
		return
	}
	if mouse.Y == 0 {
		for _, span := range f.tabSpans {
			if span.start <= mouse.X && mouse.X < span.end {
				m.setTab(span.tab)
			}
		}
	}
	row := mouse.Y - f.headerRows
	if row < 0 || row >= len(f.shown) || f.shown[row].Index < 0 {
		return
	}
	clickedText := strings.TrimSpace(f.shown[row].Text)
	if clickedText == "" {
		return
	}
	clickedKey, clicked := f.render.SelectableByLine[f.sources[f.shown[row].Index]]
	if clicked {
		m.selectedKey, m.selectingIn[m.tab] = clickedKey, true
	}
	// A row that a long step wraps onto is the start of that step's line only on its first row.
	for line, fold := range f.render.FoldKeyByLine {
		if !strings.HasPrefix(line, clickedText) {
			continue
		}
		m.openedFolds[fold] = !m.openedFolds[fold]
		if !m.openedFolds[fold] {
			delete(m.openedFolds, fold)
		}
		if clicked {
			// The fold's line and its first step take each other's place, and the selection goes with them.
			m.selectedKey = status.FoldSelectionKey(fold)
			if m.openedFolds[fold] {
				m.selectedKey = fold
			}
		}
		break
	}
}

// linkOpener is the command that opens a link in the browser, when the pane runs on the machine the
// user sits at: not over SSH, and on Linux only with a display.
func linkOpener() string {
	switch {
	case os.Getenv("SSH_CONNECTION") != "":
		return ""
	case runtime.GOOS == "darwin":
		return "open"
	case os.Getenv("DISPLAY") != "" || os.Getenv("WAYLAND_DISPLAY") != "":
		return "xdg-open"
	}
	return ""
}

func openLink(opener, url string) {
	command := exec.Command(opener, url)
	command.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if command.Start() == nil {
		go command.Wait()
	}
}
