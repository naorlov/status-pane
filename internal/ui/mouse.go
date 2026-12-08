package ui

import (
	"os"
	"os/exec"
	"runtime"
	"strings"
	"syscall"

	tea "charm.land/bubbletea/v2"

	"pitwall/internal/status"
)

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
