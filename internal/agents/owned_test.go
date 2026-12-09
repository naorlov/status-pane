package agents

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestAClaudeProcessOfAPIDFollowsThatProcessWhateverItsSession(t *testing.T) {
	home := testHome(t)
	writeFile(t, filepath.Join(home, ".claude", "sessions", fmt.Sprintf("%d.json", os.Getpid())), `{"sessionId": "resumed-as-another", "status": "waiting"}`)
	process := ClaudeProcessOf("asked-for", os.Getpid())
	process.Read()
	process.Read()
	if process.SessionID() != "resumed-as-another" || process.State() != StateWaiting {
		t.Fatalf("followed %q, %q", process.SessionID(), process.State())
	}
}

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

func TestAProcessDescendsFromItsParentsParents(t *testing.T) {
	parents := map[int]int{30: 20, 20: 10, 10: 1, 40: 1}
	for _, c := range []struct {
		pid, ancestor int
		want          bool
	}{{30, 10, true}, {30, 30, true}, {40, 10, false}, {99, 10, false}} {
		if got := descendsFrom(c.pid, c.ancestor, parents); got != c.want {
			t.Errorf("descendsFrom(%d, %d) = %v", c.pid, c.ancestor, got)
		}
	}
}
