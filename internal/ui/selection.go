package ui

import (
	"fmt"
	"strings"
)

// selectionAnchor is the line a selection of several lines runs from, and what the tab showed then:
// in another view, the selection is one line again.
type selectionAnchor struct {
	line int
	// In the status, which selects by key rather than by line: the key selected then.
	key  string
	view string
}

// shownViewKey tells apart the views a tab shows: the plan, version, file or change, for a selectionAnchor.
func (m *Model) shownViewKey() string {
	view := fmt.Sprint(m.tab, "\x00", m.chosenPlan, "\x00", m.artifactVersionsBack, "\x00", m.roundsShownFor, "\x00", m.thoughtsShownFor)
	if m.currentFile != nil {
		view += fmt.Sprint("\x00", *m.currentFile)
	}
	if m.openedChange != nil {
		view += fmt.Sprint("\x00", *m.openedChange)
	}
	return view
}

// startRangeSelection starts a selection of several lines at the selected one, unless one is started.
func (m *Model) startRangeSelection() {
	if m.selectionAnchor == nil {
		m.selectionAnchor = &selectionAnchor{m.selected, m.selectedKey, m.shownViewKey()}
	}
}

// updateRangeAnchor sets where a selection of several lines runs from on Shift+↑↓, and drops it on ↑↓.
func (m *Model) updateRangeAnchor(key Key) {
	if strings.HasPrefix(key.Name, "shift+") {
		m.startRangeSelection()
	} else {
		m.selectionAnchor = nil
	}
}

// statusRangeAnchorKey is the key the status's selection of several lines runs from, or "" when only one line is selected.
func (m *Model) statusRangeAnchorKey(selecting bool) string {
	anchor := m.selectionAnchor
	if anchor == nil || !selecting || m.tabsFocused || anchor.view != m.shownViewKey() || anchor.key == m.selectedKey {
		return ""
	}
	return anchor.key
}

// selectedRange is the first and last of the lines selected, by their index among those that can be;
// ok is false when only one is, as it is when the tab isn't selecting lines.
func (m *Model) selectedRange(selecting bool) (first, last int, ok bool) {
	anchor := m.selectionAnchor
	if anchor == nil || !selecting || m.tabsFocused || anchor.view != m.shownViewKey() || anchor.line == m.selected ||
		anchor.line >= len(m.frame.plan.SelectableLines) {
		return m.selected, m.selected, false
	}
	return min(anchor.line, m.selected), max(anchor.line, m.selected), true
}
