package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pitwall/internal/artifacts"
	"pitwall/internal/state"
)

// paneStartedOutsideARepo is the pane of a session started in a directory outside any repo, which
// wrote a plan, then a file in a repo whose origin names github.com-someone-app; it returns the repo.
func paneStartedOutsideARepo(t *testing.T) (*testPane, string) {
	p := newParallelTestPane(t)
	notes := filepath.Join(p.scratchDir, "notes")
	os.MkdirAll(notes, 0o755)
	if _, err := state.CreateSessionFolder(p.session, notes, "# Goal\nTest\n\n# Steps\n- [>] Step 0\n"); err != nil {
		t.Fatal(err)
	}
	p.Write(artifacts.Dir(p.StatusFile())+"/merge.md", "# Merge\n")
	p.Write(artifacts.OwnerFile(artifacts.Dir(p.StatusFile())+"/merge.md"), p.session+"\n")
	repo := filepath.Join(p.scratchDir, "app")
	p.Write(filepath.Join(repo, "a.py"), "before\n")
	git(t, repo, "init", "-q")
	git(t, repo, "remote", "add", "origin", "git@github.com:someone/app-"+p.session+".git")
	git(t, repo, "add", ".")
	git(t, repo, "commit", "-q", "-m", "Before the session")
	p.Write(filepath.Join(repo, "a.py"), "after\n")
	p.writeTranscript(repo, "a.py")
	p.Open()
	return p, repo
}

func TestASessionStartedOutsideARepoIsOfferedAMoveToTheProjectOfARepoItChanges(t *testing.T) {
	p, repo := paneStartedOutsideARepo(t)
	p.WaitFor(contains("This session started outside a repo"))
	oldFolder := filepath.Dir(p.StatusFile())
	p.Type("/accept-move")
	p.Press("Enter")
	project := state.ProjectDir("github.com-someone-app-" + p.session)
	moved := filepath.Join(project, p.session, "status.md")
	p.WaitFor(func(string) bool { return state.Exists(moved) })
	if target, err := os.Readlink(oldFolder); err != nil || target != filepath.Dir(moved) {
		t.Fatalf("the old folder isn't a link to the new one: %q, %v", target, err)
	}
	if !state.Exists(filepath.Join(project, "artifacts", "merge.md")) {
		t.Fatal("the session's artifact didn't move with it")
	}
	inbox := p.Read(state.SessionFile(moved, "inbox"))
	if !strings.HasPrefix(inbox, "This session moved to the project of "+state.TildePath(repo)) || !strings.Contains(inbox, filepath.Join(project, "artifacts", "merge.md")) {
		t.Fatalf("the agent is told %q", inbox)
	}
	if text := p.Text(); strings.Contains(text, "This session started outside a repo") {
		t.Fatalf("the move is still offered:\n%s", text)
	}
}

func TestKeepAnswersTheOfferForThatRepoForGood(t *testing.T) {
	p, _ := paneStartedOutsideARepo(t)
	p.WaitFor(contains("This session started outside a repo"))
	p.Type("/decline-move")
	p.Press("Enter")
	p.WaitFor(func(text string) bool { return !strings.Contains(text, "This session started outside a repo") })
	p.Open()
	p.Text()
	if text := p.Text(); strings.Contains(text, "This session started outside a repo") {
		t.Fatalf("the move is offered again after a restart:\n%s", text)
	}
}

func TestACheckoutWhoseOriginChangedOffersToMoveItsOldProjectIntoItsNewOne(t *testing.T) {
	p := newParallelTestPane(t)
	repo := filepath.Join(p.scratchDir, "app")
	os.MkdirAll(repo, 0o755)
	git(t, repo, "init", "-q")
	git(t, repo, "remote", "add", "origin", "git@github.com:someone/new-"+p.session+".git")
	oldProject := state.ProjectDir("gitlab.com-someone-old-" + p.session)
	state.RecordCheckout(oldProject, state.Checkout{Root: repo, Origin: "git@gitlab.com:someone/old.git", InRepo: true})
	p.Write(filepath.Join(oldProject, "plans", "1-api.approved.md"), "# API\n")
	statusFile, err := state.CreateSessionFolder(p.session, repo, "# Goal\nTest\n\n# Steps\n- [>] Step 0\n")
	if err != nil {
		t.Fatal(err)
	}
	state.NoteOriginChange(statusFile)
	p.Open()
	p.WaitFor(contains("This checkout's origin now names"))
	p.Type("/accept-move")
	p.Press("Enter")
	newProject := state.ProjectDirOf(statusFile)
	p.WaitFor(func(string) bool { return state.Exists(filepath.Join(newProject, "plans", "1-api.approved.md")) })
	if moved := p.Read(filepath.Join(oldProject, state.MovedToFile)); moved != filepath.Base(newProject)+"\n" {
		t.Fatalf("the old project's moved-to holds %q", moved)
	}
	if text := p.Text(); strings.Contains(text, "This checkout's origin now names") {
		t.Fatalf("the move is still offered:\n%s", text)
	}
}
