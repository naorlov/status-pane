package ui

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"pitwall/internal/agents"
	"pitwall/internal/childterm"
	"pitwall/internal/hooks"
	"pitwall/internal/state"
)

func TestAKimiThePaneStartedHasATabNamedKimiThatWaitsForItsFirstPrompt(t *testing.T) {
	p := newParallelTestPane(t)
	p.OpenWithAgent("kimi", agents.KimiPendingSessionID, "sleep 30")
	p.WaitFor(contains("waiting for Kimi's first prompt"))
	if tabs := p.Rows()[0]; !strings.Contains(tabs, "Kimi") || strings.Contains(tabs, "Claude") {
		t.Fatalf("the tabs are %q", tabs)
	}
	if p.model.tab != "Claude" {
		t.Fatalf("the pane opened on %s, not on Kimi's screen", p.model.tab)
	}
	if !p.model.keysGoToClaude() {
		t.Fatal("keys stay with the pane, so Kimi's trust question and first prompt can't be answered without Ctrl+K")
	}
}

func TestKimisInputIsReadBetweenItsRulesNotFromTheMessagesSentAbove(t *testing.T) {
	rule := strings.Repeat("─", 20)
	for screen, shows := range map[string]bool{
		"❯ " + hooks.InboxHeader + `\r\n` + rule + `\r\n\r\n` + rule:  false,
		rule + `\r\n[paste #1 +12 lines]\r\n` + rule + `\r\n  status`: true,
		rule + `\r\n` + hooks.InboxHeader + `\r\n` + rule:             true,
	} {
		kimi, err := childterm.Start(exec.Command("sh", "-c", "printf '"+screen+"'; sleep 30"), 80, 24)
		if err != nil {
			t.Fatal(err)
		}
		for deadline := time.Now().Add(5 * time.Second); kimiInputShowsRequests(kimi) != shows; time.Sleep(10 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("Kimi's input read as showing requests is %v for %q", !shows, screen)
			}
		}
		kimi.End()
	}
}

func TestSlashAgentReplacesTheStartedAgentAfterAskingMidTurn(t *testing.T) {
	p := newParallelTestPane(t)
	p.WriteSteps(1, "")
	p.OpenWithClaude("sleep 30")
	started := p.model.claude
	p.SetClaudeStatus("busy")
	p.Type("/agent kimi")
	p.Press("Enter")
	p.WaitFor(contains("Claude is working: Enter ends it for Kimi, Esc keeps it"))
	p.Press("Escape")
	p.WaitFor(func(text string) bool { return !strings.Contains(text, "Enter ends it") })
	if p.model.claude != started {
		t.Fatal("Esc didn't keep Claude")
	}
	p.Type("/agent kimi")
	p.Press("Enter")
	p.WaitFor(contains("Enter ends it for Kimi"))
	p.Press("Enter")
	p.WaitFor(contains("waiting for Kimi's first prompt"))
	if p.model.claude == started || p.model.agent.AgentName() != "Kimi" {
		t.Fatal("Claude wasn't put out of place by Kimi")
	}
	select {
	case <-started.Exited():
	case <-time.After(5 * time.Second):
		t.Fatal("the Claude put out of place still runs")
	}
}

func TestKimiIsOfferedNoCdNorRenameWhichOnlyClaudeCodeHas(t *testing.T) {
	var names []string
	for _, command := range SlashCommands(CommandContext{HasStartedAgent: true, CanSwitchAgent: true, AgentName: "Kimi"}) {
		names = append(names, command.Name)
	}
	if slices.Contains(names, "/cd") || slices.Contains(names, "/rename") || !slices.Contains(names, "/agent claude") {
		t.Fatalf("Kimi is offered %v", names)
	}
}

func TestRequestsTypedBeforeKimiOpensItsSessionAreQueuedForThatSession(t *testing.T) {
	p := newTestPaneInItsOwnHome(t)
	p.OpenWithAgent("kimi", agents.KimiPendingSessionID, "sleep 30")
	// Kimi's own screen takes the keys until it has a session, so the requests are typed in another tab.
	p.Press("C-t")
	p.Type("first")
	p.Press("Enter")
	p.Type("second")
	p.Press("Enter")
	presence := filepath.Join(p.home, ".kimi-code", "sessions", "workdir", "session_opened", "presence", fmt.Sprintf("%d-1.json", p.model.claude.PID()))
	p.Write(presence, "{}")
	p.WaitFor(func(string) bool { return p.model.sessionID() == "session_opened" })
	if inbox := p.Read(state.WithSuffix(state.StatusFile("session_opened"), ".inbox")); inbox != "first\nsecond\n" {
		t.Fatalf("the session's inbox holds %q", inbox)
	}
	if _, err := os.Stat(state.WithSuffix(state.StatusFile(agents.KimiPendingSessionID), ".inbox")); err == nil {
		t.Fatal("the requests were left behind too")
	}
}
