package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// writePastSession gives the pane's working directory a Claude Code session titled title, last
// written ago.
func (p *testPane) writePastSession(id, title string, ago time.Duration) {
	p.t.Helper()
	dir, _ := os.Getwd()
	transcript := filepath.Join(p.home, ".claude", "projects", regexp.MustCompile(`[^A-Za-z0-9]`).ReplaceAllString(dir, "-"), id+".jsonl")
	p.Write(transcript, fmt.Sprintf(`{"type":"ai-title","aiTitle":%q}`+"\n", title))
	when := time.Now().Add(-ago)
	os.Chtimes(transcript, when, when)
}

func TestSlashSessionsListsThePastSessionsAndEnterTakesOneUp(t *testing.T) {
	p := newTestPaneInItsOwnHome(t)
	p.WriteSteps(1, "")
	p.writePastSession(p.session, "The one shown", time.Minute)
	p.writePastSession("zz-test-earlier", "Earlier work", 3*time.Hour)
	p.Write(p.statusFileOf("zz-test-earlier"), "# Goal\nShip the list\n\n# Waiting on you\n- Which?\n\n# Steps\n- [x] one\n- [ ] two\n")
	p.OpenWithClaude("sleep 30")
	started := p.model.claude
	p.Type("/sessions")
	p.Press("Enter")
	text := p.WaitFor(contains("Sessions", "The one shown", "claude · 3h", "Ship the list", "1/2 ?"))
	if strings.Index(text, "The one shown") > strings.Index(text, "Earlier work") || !strings.Contains(text, "· this") {
		t.Fatalf("not newest first, or the session shown isn't marked:\n%s", text)
	}
	p.Press("Enter")
	if p.model.sessionPicker == nil || p.model.claude != started {
		t.Fatal("Enter took up the session the pane already shows")
	}
	p.Press("Down", "Enter")
	p.WaitFor(func(text string) bool { return !strings.Contains(text, "Sessions") })
	if p.model.claude == started || p.model.sessionID() != "zz-test-earlier" {
		t.Fatalf("the pane is on %q", p.model.sessionID())
	}
}

func TestTakingUpASessionOpenElsewhereAsksFirst(t *testing.T) {
	p := newTestPaneInItsOwnHome(t)
	p.WriteSteps(1, "")
	p.writePastSession("zz-test-elsewhere", "Its title", time.Hour)
	p.Write(filepath.Join(p.home, ".claude", "sessions", fmt.Sprintf("%d.json", os.Getpid())), `{"sessionId":"zz-test-elsewhere"}`)
	p.OpenWithClaude("sleep 30")
	started := p.model.claude
	p.Type("/sessions")
	p.Press("Enter")
	p.WaitFor(contains("claude · 1h · live"))
	p.Press("Enter")
	p.WaitFor(contains("Open elsewhere: Enter takes it up, Esc keeps Claude"))
	p.Press("Escape")
	p.WaitFor(func(text string) bool { return !strings.Contains(text, "Open elsewhere") })
	if p.model.claude != started {
		t.Fatal("Esc didn't keep Claude")
	}
}

func TestAPaneFollowingAnAgentItDidntStartListsTheSessionsOnly(t *testing.T) {
	p := newTestPaneInItsOwnHome(t)
	p.WriteSteps(1, "")
	p.writePastSession("zz-test-earlier", "Earlier work", time.Hour)
	p.Open()
	p.Type("/sessions")
	p.Press("Enter")
	p.WaitFor(contains("Earlier work", "this pane didn't start its agent"))
	p.Press("Enter")
	if p.model.sessionPicker == nil || p.model.sessionID() != p.session {
		t.Fatal("a pane that didn't start its agent took up a session")
	}
	p.Press("Escape")
	p.WaitFor(func(text string) bool { return !strings.Contains(text, "Earlier work") })
}
