package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// mouseRecorder stands in for a Claude that turns on SGR mouse reporting when mouseOn, then
// shows "ready" and keeps what it is sent in file.
func mouseRecorder(file string, mouseOn bool) string {
	modes := ""
	if mouseOn {
		modes = `\033[?1002h\033[?1006h`
	}
	return fmt.Sprintf(`stty raw -echo; printf '%sready'; cat > %q`, modes, file)
}

// openClaudeTab starts the pane with script as its agent and shows the agent's tab once script is ready.
func (p *testPane) openClaudeTab(script string) {
	p.t.Helper()
	p.WriteSteps(1, "")
	p.OpenWithClaude(script)
	p.Press("C-S-t")
	p.WaitFor(contains("ready"))
}

func TestMouseEventsInsideTheClaudeTabsBorderReachClaudeAtItsOwnCells(t *testing.T) {
	p := newParallelTestPane(t)
	sent := filepath.Join(p.scratchDir, "sent")
	p.openClaudeTab(mouseRecorder(sent, true))
	inside := p.model.frame.claudeScreen.Min
	p.Click(inside.X+3, inside.Y+2)
	p.Type(fmt.Sprintf("\x1b[<65;%d;%dM", inside.X+1, inside.Y+1))
	waitForFile(t, sent, "\x1b[<0;4;3M\x1b[<0;4;3m\x1b[<65;1;1M")
}

func TestMouseEventsOutsideTheClaudeTabsBorderStayWithThePane(t *testing.T) {
	p := newParallelTestPane(t)
	sent := filepath.Join(p.scratchDir, "sent")
	p.openClaudeTab(mouseRecorder(sent, true))
	corner := p.model.frame.claudeScreen.Min
	p.Click(corner.X-1, corner.Y-1)
	tab := p.model.frame.tabSpans[0]
	p.Click(tab.start, 0)
	if p.model.tab != tab.tab {
		t.Fatalf("a click on the %s tab left the pane on %s", tab.tab, p.model.tab)
	}
	time.Sleep(200 * time.Millisecond)
	if text, _ := os.ReadFile(sent); len(text) > 0 {
		t.Fatalf("clicks outside the border reached the agent: %q", text)
	}
}

func TestAClaudeWithoutMouseReportingIsSentNoMouseEvents(t *testing.T) {
	p := newParallelTestPane(t)
	sent := filepath.Join(p.scratchDir, "sent")
	p.openClaudeTab(mouseRecorder(sent, false))
	inside := p.model.frame.claudeScreen.Min
	p.Click(inside.X+3, inside.Y+2)
	p.Press("C-k", "x")
	waitForFile(t, sent, "x")
}
