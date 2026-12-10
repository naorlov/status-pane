package projects

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"pitwall/internal/state"
)

func TestMigrateMovesEachSessionIntoItsStartDirsProjectAndLosesNoFile(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, "state"))
	stateDir := state.Dir()
	notes := filepath.Join(home, "notes")
	os.MkdirAll(notes, 0o755)
	write(t, filepath.Join(home, ".claude", "projects", "-notes", "aaaa.jsonl"), `{"type":"summary"}`+"\n"+`{"cwd":"`+notes+`"}`+"\n")
	write(t, filepath.Join(home, ".claude", "projects", "-notes", "bbbb.jsonl"), `{"cwd":"`+notes+`"}`+"\n")
	old := time.Now().Add(-time.Hour)
	for name, text := range map[string]string{
		"aaaa.md":                            "# Goal\nA\n",
		"aaaa.inbox":                         "a request\n",
		"aaaa.plan":                          "# Cache the reads\n",
		"aaaa.plan.answered":                 "1\n",
		"aaaa.plan.2.approved":               "# Second\n",
		"aaaa.plan.2.thoughts":               "thoughts\n",
		"aaaa.plans/input-box.md":            "# Input box\n",
		"aaaa.plans/draft-1.thoughts":        "a draft\n",
		"aaaa.artifacts/merge.md":            "# Merge\n",
		"aaaa.artifacts/merge.versions/1.md": "# Merge\n",
		"aaaa.artifacts/archive/runbook.md":  "# Runbook\n",
		"bbbb.md":                            "# Goal\nB\n",
		"bbbb.plan.1.approved":               "# First\n",
		"bbbb.agents/fork.md":                "# Steps\n",
		"cccc.md":                            "# Goal\nC\n",
		"cccc.plan.approved":                 "# Older\n",
		"cccc.plan.rejected":                 "# Newer\n",
		"cccc.plan.rounds.json":              "{}\n",
		"settings.json":                      "{}\n",
		"stray.txt":                          "?\n",
		"later/" + strings.ReplaceAll(notes, "/", "-") + "/2026-12-01-100000.md": "See ~/.local/state/pitwall/bbbb.plan.1.approved\n",
	} {
		write(t, filepath.Join(stateDir, name), text)
	}
	os.Chtimes(filepath.Join(stateDir, "bbbb.plan.1.approved"), old, old)
	os.Chtimes(filepath.Join(stateDir, "cccc.plan.approved"), old.Add(-time.Hour), old.Add(-time.Hour))
	before := files(t, stateDir)

	migration, err := Migrate(stateDir)
	if err != nil {
		t.Fatal(err)
	}
	if migration.FilesBefore != len(before) || migration.FilesBefore+migration.FilesWritten != migration.FilesAfter {
		t.Errorf("files: %d before, %d written, %d after", migration.FilesBefore, migration.FilesWritten, migration.FilesAfter)
	}
	project := "home-notes"
	if got := files(t, filepath.Join(stateDir, project)); !slices.Equal(got, []string{
		"aaaa/inbox", "aaaa/start-dir", "aaaa/status.md",
		"artifacts/archive/runbook.md", "artifacts/merge.md", "artifacts/merge.owner", "artifacts/merge.versions/1.md", "artifacts/runbook.owner",
		"bbbb/agents/fork.md", "bbbb/start-dir", "bbbb/status.md",
		"later/2026-12-01-100000.md",
		"plans/1-first.approved.md", "plans/1-first.approved.owner",
		"plans/2-second.approved.md", "plans/2-second.approved.owner", "plans/2-second.approved.thoughts",
		"plans/cache-the-reads.answered", "plans/cache-the-reads.md", "plans/cache-the-reads.owner",
		"plans/draft-1.owner", "plans/draft-1.thoughts",
		"plans/input-box.md", "plans/input-box.owner",
	}) {
		t.Errorf("the project holds %q", got)
	}
	if got := files(t, filepath.Join(stateDir, state.UnsortedProject)); !slices.Equal(got, []string{
		"cccc/status.md",
		"plans/1-older.approved.md", "plans/1-older.approved.owner",
		"plans/2-newer.rejected.md", "plans/2-newer.rejected.owner", "plans/2-newer.rejected.rounds.json",
	}) {
		t.Errorf("unsorted/ holds %q", got)
	}
	if !slices.Equal(migration.Left, []string{"stray.txt"}) || !state.Exists(filepath.Join(stateDir, "stray.txt")) || !state.Exists(filepath.Join(stateDir, "settings.json")) {
		t.Errorf("left where they were: %q", migration.Left)
	}
	if got := read(t, filepath.Join(stateDir, project, "later", "2026-12-01-100000.md")); got != "See ~/state/pitwall/home-notes/plans/1-first.approved.md\n" {
		t.Errorf("the idea reads %q", got)
	}
	if owner := state.Owner(filepath.Join(stateDir, project, "plans", "1-first.approved.owner")); owner != "bbbb" {
		t.Errorf("the first plan's owner is %q", owner)
	}
}
