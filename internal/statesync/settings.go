package statesync

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"pitwall/internal/state"
)

// syncSettingsKey, in the state repo's own config, which never leaves the machine, is false on a
// machine whose panes keep their settings to themselves.
const syncSettingsKey = "pitwall.syncSettings"

// SettingsFile is the file the panes keep their settings in: settings.json, which syncs, unless this
// machine has turned that off, when it is settings.local.json, which doesn't.
func SettingsFile(stateDir string) string {
	if IsRepo(stateDir) {
		value, _ := state.Git("", "config", "--file", filepath.Join(stateDir, ".git", "config"), "--type=bool", "--get", syncSettingsKey)
		if strings.TrimSpace(value) == "false" {
			return filepath.Join(stateDir, "settings.local.json")
		}
	}
	return filepath.Join(stateDir, "settings.json")
}

// SetSettingsSynced makes the panes on this machine share settings.json with the other machines, or
// keep settings.local.json to themselves, a copy of settings.json the first time.
func SetSettingsSynced(stateDir string, synced bool) error {
	if !IsRepo(stateDir) {
		return ErrNotARepo
	}
	local := filepath.Join(stateDir, "settings.local.json")
	if !synced && !state.Exists(local) {
		if text, err := os.ReadFile(filepath.Join(stateDir, "settings.json")); err == nil {
			if err := os.WriteFile(local, text, 0o644); err != nil {
				return err
			}
		}
	}
	_, err := repo{dir: stateDir}.git(nil, "config", "--bool", syncSettingsKey, fmt.Sprint(synced))
	return err
}
