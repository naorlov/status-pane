package ui

import (
	"encoding/json"
	"os"
	"path/filepath"

	"pitwall/internal/state"
)

// settings are the choices every pane shares, kept across restarts.
type settings struct {
	SplitView map[string]bool `json:"split_view"`
}

func defaultSettingsPath() string { return filepath.Join(state.Dir(), "settings.json") }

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
