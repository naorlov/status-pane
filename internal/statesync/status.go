package statesync

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

// LastSync is how the last sync went, which the Later tab shows.
type LastSync struct {
	SyncedAt time.Time `json:"synced_at,omitzero"`
	FailedAt time.Time `json:"failed_at,omitzero"`
	Error    string    `json:"error,omitempty"`
}

// LastSyncFile is where a sync records how it went.
func LastSyncFile(stateDir string) string {
	return filepath.Join(stateDir, ".git", "pitwall-last-sync.json")
}

// ReadLastSync is how the last sync of the state dir went; zero when it never ran.
func ReadLastSync(stateDir string) LastSync {
	var last LastSync
	if text, err := os.ReadFile(LastSyncFile(stateDir)); err == nil {
		json.Unmarshal(text, &last)
	}
	return last
}

func recordLastSync(stateDir string, syncErr error, now time.Time) {
	last := ReadLastSync(stateDir)
	if syncErr == nil {
		last = LastSync{SyncedAt: now}
	} else {
		last.FailedAt, last.Error = now, syncErr.Error()
	}
	if text, err := json.Marshal(last); err == nil {
		os.WriteFile(LastSyncFile(stateDir)+".writing", text, 0o644)
		os.Rename(LastSyncFile(stateDir)+".writing", LastSyncFile(stateDir))
	}
}
