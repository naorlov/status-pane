package agents

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestTheLastClaudeSessionInADirectoryIsItsNewestTranscript(t *testing.T) {
	home := testHome(t)
	project := filepath.Join(home, ".claude", "projects", "-work-my-repo-v1-2")
	writeFile(t, filepath.Join(project, "older.jsonl"), "{}\n")
	writeFile(t, filepath.Join(project, "newer.jsonl"), "{}\n")
	writeFile(t, filepath.Join(project, "notes.txt"), "")
	past := time.Now().Add(-time.Hour)
	os.Chtimes(filepath.Join(project, "older.jsonl"), past, past)
	if got := LastClaudeSessionIn("/work/my_repo/v1.2"); got != "newer" {
		t.Fatalf("LastClaudeSessionIn() = %q", got)
	}
	if got := LastClaudeSessionIn("/elsewhere"); got != "" {
		t.Fatalf("LastClaudeSessionIn() of a directory with no sessions = %q", got)
	}
}
