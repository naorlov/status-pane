package ui

import (
	"encoding/json"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// git runs git in repo as a user named t, and returns what it prints.
func git(t *testing.T, repo string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", repo, "-c", "user.name=t", "-c", "user.email=t@t"}, args...)...).Output()
	if err != nil {
		t.Fatalf("git %s: %v", strings.Join(args, " "), err)
	}
	return string(out)
}

// sessionWithTwoHunks writes a repo whose a.py changed in two places far apart, a new b.py, and the
// session's transcript, which wrote both; it returns the repo.
func (p *testPane) sessionWithTwoHunks() string {
	t := p.t
	t.Helper()
	repo := filepath.Join(p.home, "repo")
	var lines []string
	for n := 1; n <= 30; n++ {
		lines = append(lines, "line "+strconv.Itoa(n)+"\n")
	}
	p.Write(filepath.Join(repo, "a.py"), strings.Join(lines, ""))
	git(t, repo, "init", "-q")
	git(t, repo, "add", ".")
	git(t, repo, "commit", "-q", "-m", "Before the session")
	repos, _ := json.Marshal(map[string]string{repo: strings.TrimSpace(git(t, repo, "rev-parse", "HEAD"))})
	p.Write(p.SessionFile(".repos"), string(repos))
	lines[2], lines[24] = "early change\n", "late change\n"
	p.Write(filepath.Join(repo, "a.py"), strings.Join(lines, ""))
	p.Write(filepath.Join(repo, "b.py"), "new file\n")
	p.writeTranscript(repo, "a.py", "b.py")
	return repo
}

// writeTranscript writes the session's transcript, in which the agent, working in repo, wrote files.
func (p *testPane) writeTranscript(repo string, files ...string) {
	p.t.Helper()
	var edits []map[string]any
	for _, name := range files {
		edits = append(edits, map[string]any{"type": "tool_use", "name": "Write", "input": map[string]any{"file_path": filepath.Join(repo, name)}})
	}
	record, _ := json.Marshal(map[string]any{"cwd": repo, "timestamp": "2026-12-07T10:00:00Z", "message": map[string]any{"content": edits}})
	p.Write(filepath.Join(p.home, ".claude", "projects", "p", testSession+".jsonl"), string(record)+"\n")
}

func TestShiftArrowsGoFromHunkToHunkAndOnToTheNextFile(t *testing.T) {
	p := newTestPane(t)
	p.WriteSteps(2, "")
	p.sessionWithTwoHunks()
	p.Open()
	p.Press("C-t", "C-t")
	p.WaitFor(contains("+early change"))
	p.Press("S-Down")
	p.WaitFor(func(string) bool { return strings.HasPrefix(p.SelectedRow(), "a.py:1") })
	p.Press("S-Down")
	p.WaitFor(func(string) bool { return strings.HasPrefix(p.SelectedRow(), "a.py:22") })
	p.Press("S-Down")
	p.WaitFor(func(text string) bool {
		return strings.Contains(text, "+new file") && strings.HasPrefix(p.SelectedRow(), "b.py:1")
	})
	p.Press("S-Up")
	p.WaitFor(func(text string) bool {
		return strings.Contains(text, "+late change") && strings.HasPrefix(p.SelectedRow(), "a.py:22")
	})
}

func TestCtrlYInTheDiffReviewsTheHunkAndTheLastOneTheFile(t *testing.T) {
	p := newTestPane(t)
	p.WriteSteps(2, "")
	p.sessionWithTwoHunks()
	p.Open()
	p.Press("C-t", "C-t")
	p.WaitFor(contains("+early change"))
	p.Press("S-Down", "C-y")
	p.WaitFor(func(text string) bool {
		return !strings.Contains(text, "+early change") && strings.Contains(text, "+late change") && strings.HasPrefix(p.SelectedRow(), "a.py:22")
	})
	p.Press("C-y")
	p.WaitFor(contains("+new file"))
	p.Press("C-f")
	p.WaitFor(contains("✓ a.py · reviewed"))
	p.Advance(reviewedFileStaysListedFor)
	p.WaitFor(func(text string) bool { return !strings.Contains(text, "a.py") })
}
