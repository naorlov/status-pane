package ui

import (
	"os/exec"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"pitwall/internal/childterm"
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
