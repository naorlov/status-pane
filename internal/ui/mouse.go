package ui

import (
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"syscall"

	tea "charm.land/bubbletea/v2"

	"pitwall/internal/changes"
	"pitwall/internal/status"
)

func (m *Model) mouse(msg tea.MouseMsg) {
	f := &m.frame
	mouse := msg.Mouse()
	urlAt := func() string {
		// In the editor a click places the caret, on a link too.
		if f.editorShown && f.headerRows <= mouse.Y && mouse.Y < f.bodyBottom {
			return ""
		}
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
	row, column := mouse.Y-f.headerRows, mouse.X
	switch {
	case f.listArrowShown && row == 0 && column == 0 && changes.ChangesListWidth(UsableWidth(m.width), new(true)) == 0:
		// Too narrow for the list beside: the ◀ shows it in place, as ← does.
		m.planListFocused = true
		return
	case f.listArrowShown && row == 0 && column == 0 || f.left > 0 && row >= 0 && column == f.left-1:
		// The ◀ shows the list beside, and its divider hides it, as Ctrl+B does.
		beside := f.left == 0
		m.splitView, m.planListFocused = &beside, false
		return
	case len(f.shownPlanListFiles) > 0 && row >= 0 && (f.planListCoversBody || column < f.left):
		// Beside the plan the list keeps the focus; in its place, the plan clicked takes it back.
		if row < len(f.shownPlanListFiles) {
			m.chosenPlan, m.planListFocused = f.shownPlanListFiles[row], f.left > 0
			m.selected, m.scroll, m.scrollToSelection = 0, 0, true
		}
		return
	case len(f.shownPlanListFiles) > 0 && row >= 0:
		m.planListFocused = false
	}
	if row < 0 || row >= len(f.shown) || f.shown[row].Index < 0 {
		return
	}
	bodyRow := f.shown[row].Index
	if f.editorShown && column >= f.left && f.sources[bodyRow] >= 0 {
		line := f.sources[bodyRow]
		m.editor.HasFocus = true
		m.editor.PlaceCaret(line, bodyRow-slices.Index(f.sources, line), column-f.left-LabelGutterWidth, f.editorWidth)
	}
	clickedText := strings.TrimSpace(f.shown[row].Text)
	if clickedText == "" {
		return
	}
	if item := slices.Index(f.plan.SelectableLineRows, f.sources[bodyRow]); item >= 0 && m.editor == nil {
		// A click selects the line, in select mode if the tab was in input mode.
		m.selected, m.selectingIn[m.tab] = item, true
	}
	clickedKey, clicked := "", false
	if f.document == nil {
		clickedKey, clicked = f.render.SelectableByLine[f.sources[bodyRow]]
	}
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
