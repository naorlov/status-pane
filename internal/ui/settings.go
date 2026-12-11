package ui

import (
	"encoding/json"
	"os"

	"pitwall/internal/state"
	"pitwall/internal/statesync"
)

// settings are the choices every pane shares, kept across restarts.
type settings struct {
	SplitView map[string]bool `json:"split_view"`
	// UpdateCheck false stops panes looking for new commits of pitwall.
	UpdateCheck *bool `json:"update_check,omitempty"`
}

// defaultSettingsPath is settings.json, shared with the other machines the state dir syncs with,
// unless this machine keeps its settings to itself.
func defaultSettingsPath() string { return statesync.SettingsFile(state.Dir()) }

func readSettings(path string) settings {
	var saved settings
	if data, err := os.ReadFile(path); err == nil {
		json.Unmarshal(data, &saved)
	}
	if saved.SplitView == nil {
		saved.SplitView = map[string]bool{}
	}
	return saved
}

func (m *Model) splitViewIn(tab string) *bool {
	if beside, ok := m.splitView[tab]; ok {
		return &beside
	}
	return nil
}

// setSplitView shows or hides the list beside tab's text, and saves that for tab alone, keeping what
// another pane may have saved since for the other tabs.
func (m *Model) setSplitView(tab string, beside bool) {
	m.splitView[tab] = beside
	saved := readSettings(m.settingsFile)
	saved.SplitView[tab] = beside
	if data, err := json.Marshal(saved); err == nil {
		os.WriteFile(m.settingsFile, data, 0o644)
	}
}
