package ui

import (
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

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
	case m.answerBox != nil && len(m.answerBox.Options) > 0 && m.answerBox.OptionReferenceSpan == nil && key.IsEnter():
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
