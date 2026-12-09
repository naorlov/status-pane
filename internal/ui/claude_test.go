package ui

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"pitwall/internal/childterm"
	"pitwall/internal/hooks"
	"pitwall/internal/state"
)

// OpenWithClaude starts the pane as `pitwall` does when it starts Claude itself, with script in Claude's place.
func (p *testPane) OpenWithClaude(script string) *testPane {
	p.t.Helper()
	child, err := childterm.Start(exec.Command("sh", "-c", script), 80, 24)
	if err != nil {
		p.t.Fatal(err)
	}
	p.t.Cleanup(child.End)
	p.model = NewWithClaude(state.StatusFile(p.session), child)
	model := p.model
	p.t.Cleanup(func() { model.changes.WaitForRead() })
	p.model.now = time.Now
	p.send(tea.WindowSizeMsg{Width: testWidth, Height: testHeight})
	return p
}

func (p *testPane) WaitToQuit() {
	p.t.Helper()
	for deadline := time.Now().Add(5 * time.Second); !p.model.quitting; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			p.t.Fatal("the pane never quit")
		}
		p.send(tickMsg(time.Now()))
	}
}

func TestThePaneQuitsWhenTheClaudeItStartedExits(t *testing.T) {
	p := newParallelTestPane(t)
	p.WriteSteps(1, "")
	p.OpenWithClaude("exit 0")
	p.WaitToQuit()
}

func TestCtrlCTwiceEndsTheClaudeThePaneStarted(t *testing.T) {
	p := newParallelTestPane(t)
	p.WriteSteps(1, "")
	p.OpenWithClaude("sleep 30")
	p.Press("C-c")
	if p.model.quitting {
		t.Fatal("one Ctrl+C ended Claude")
	}
	p.WaitFor(func(text string) bool { return strings.Contains(text, "Ctrl+C again ends Claude") })
	p.Press("x", "C-c")
	if p.model.quitting {
		t.Fatal("a Ctrl+C after another key ended Claude")
	}
	p.Press("C-c")
	if !p.model.quitting {
		t.Fatal("Ctrl+C twice didn't end Claude")
	}
}

// SetClaudeStatus writes the record Claude Code keeps of its process, saying it is busy, idle or waiting.
func (p *testPane) SetClaudeStatus(status string) {
	p.t.Helper()
	record := filepath.Join(p.home, ".claude", "sessions", fmt.Sprintf("%d.json", p.model.claude.PID()))
	p.Write(record, fmt.Sprintf(`{"sessionId": %q, "status": %q}`, p.session, status))
	p.t.Cleanup(func() { os.Remove(record) })
}

// typingRecorder stands in for Claude: it turns on bracketed paste and keeps what it is sent in file.
func typingRecorder(file string) string {
	return fmt.Sprintf(`stty raw -echo; printf '\033[?2004h'; cat > %q`, file)
}

func waitForFile(t *testing.T, path, want string) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		text, _ := os.ReadFile(path)
		if string(text) == want {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s holds %q, not %q", path, text, want)
		}
	}
}

func TestARequestIsTypedIntoTheClaudeThePaneStartedAsOnePastedMessage(t *testing.T) {
	p := newParallelTestPane(t)
	p.WriteSteps(1, "")
	typed := filepath.Join(p.scratchDir, "typed")
	p.OpenWithClaude(typingRecorder(typed))
	p.SetClaudeStatus("busy")
	p.Type("use a dataclass")
	p.Press("Enter")
	p.Rows()
	waitForFile(t, typed, "\x1b[200~"+hooks.InboxHeader+"\nuse a dataclass\n"+hooks.RequestInstructions+"\x1b[201~\r")
	if inbox, _ := os.ReadFile(p.SessionFile(".inbox")); len(inbox) > 0 {
		t.Fatalf("the inbox still holds %q", inbox)
	}
	if delivered := p.Read(p.SessionFile(".delivered")); delivered != "use a dataclass\n" {
		t.Fatalf("delivered = %q", delivered)
	}
}

func TestRequestsWaitWhileClaudeWaitsForAKey(t *testing.T) {
	p := newParallelTestPane(t)
	p.WriteSteps(1, "")
	typed := filepath.Join(p.scratchDir, "typed")
	p.OpenWithClaude(typingRecorder(typed))
	p.SetClaudeStatus("waiting")
	p.Type("first")
	p.Press("Enter")
	p.Type("second")
	p.Press("Enter")
	p.Rows()
	time.Sleep(100 * time.Millisecond)
	if text, _ := os.ReadFile(typed); len(text) > 0 {
		t.Fatalf("typed while Claude waited for a key: %q", text)
	}
	p.SetClaudeStatus("idle")
	p.Rows()
	p.Rows()
	waitForFile(t, typed, "\x1b[200~"+hooks.InboxHeader+"\nfirst\nsecond\n"+hooks.RequestInstructions+"\x1b[201~\r")
}
