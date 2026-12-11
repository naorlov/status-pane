package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"pitwall/internal/agents"
)

// fakeClaude is a program that writes the directory it runs in, its arguments and its environment
// to a file, as `claude` would be started.
func fakeClaude(t *testing.T) (program, record string) {
	t.Helper()
	dir := t.TempDir()
	program, record = filepath.Join(dir, "claude"), filepath.Join(dir, "record")
	script := "#!/bin/sh\n{ pwd; printf '%s\\n' \"$@\"; env; } > " + record + ".part && mv " + record + ".part " + record + "\nsleep 30\n"
	if err := os.WriteFile(program, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return program, record
}

func readRecord(t *testing.T, record string) string {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if text, err := os.ReadFile(record); err == nil {
			return string(text)
		}
	}
	t.Fatal("the program never started")
	return ""
}

func testHome(t *testing.T) string {
	home, _ := filepath.EvalSymlinks(t.TempDir())
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", "")
	t.Setenv("REX_BLOCK", "block:beside")
	t.Setenv("TMUX", "/tmp/tmux-socket,1,0")
	return home
}

func TestANewClaudeGetsASessionIDOfItsOwnAndToldThePanePastesRequests(t *testing.T) {
	home := testHome(t)
	program, record := fakeClaude(t)
	child, sessionID, err := startAgent("claude", program, home, false)
	if err != nil {
		t.Fatal(err)
	}
	defer child.End()
	if !regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`).MatchString(sessionID) {
		t.Fatalf("session id %q is no UUID", sessionID)
	}
	text := readRecord(t, record)
	if !strings.HasPrefix(text, home+"\n--session-id\n"+sessionID+"\n--append-system-prompt\n") {
		t.Fatalf("started as:\n%s", text)
	}
	if !strings.Contains(text, "\nPITWALL_PANE_PASTES_REQUESTS=1\n") {
		t.Fatalf("not told the pane types requests:\n%s", text)
	}
	if strings.Contains(text, "REX_BLOCK=") || strings.Contains(text, "TMUX=") {
		t.Fatalf("told it runs in a pane of Rex or tmux:\n%s", text)
	}
}

func TestResumingStartsClaudeOnTheDirectorysLastSession(t *testing.T) {
	home := testHome(t)
	transcript := filepath.Join(home, ".claude", "projects", regexp.MustCompile(`[^A-Za-z0-9]`).ReplaceAllString(home, "-"), "earlier-session.jsonl")
	os.MkdirAll(filepath.Dir(transcript), 0o755)
	os.WriteFile(transcript, []byte("{}\n"), 0o644)
	program, record := fakeClaude(t)
	child, sessionID, err := startAgent("claude", program, home, true)
	if err != nil {
		t.Fatal(err)
	}
	defer child.End()
	if sessionID != "earlier-session" {
		t.Fatalf("session id = %q", sessionID)
	}
	if text := readRecord(t, record); !strings.HasPrefix(text, home+"\n--resume\nearlier-session\n") {
		t.Fatalf("started as:\n%s", text)
	}
}

func TestResumingWithNoSessionInTheDirectoryFails(t *testing.T) {
	home := testHome(t)
	program, _ := fakeClaude(t)
	if _, _, err := startAgent("claude", program, home, true); err == nil || !strings.Contains(err.Error(), "no Claude Code session") {
		t.Fatalf("err = %v", err)
	}
}

func TestANewKimiStartsWithNoArgumentsAndIsToldThePanePastesRequests(t *testing.T) {
	home := testHome(t)
	program, record := fakeClaude(t)
	child, sessionID, err := startAgent("kimi", program, home, false)
	if err != nil {
		t.Fatal(err)
	}
	defer child.End()
	if sessionID != agents.KimiPendingSessionID {
		t.Fatalf("session id = %q", sessionID)
	}
	text := readRecord(t, record)
	if args, _, _ := strings.Cut(strings.TrimPrefix(text, home+"\n"), "\n"); strings.HasPrefix(args, "-") {
		t.Fatalf("started with arguments:\n%s", text)
	}
	if !strings.Contains(text, "\nPITWALL_PANE_PASTES_REQUESTS=1\n") {
		t.Fatalf("not told the pane types requests:\n%s", text)
	}
}

func TestResumingKimiContinuesTheDirectorysLastSession(t *testing.T) {
	home := testHome(t)
	program, record := fakeClaude(t)
	child, _, err := startAgent("kimi", program, home, true)
	if err != nil {
		t.Fatal(err)
	}
	defer child.End()
	if text := readRecord(t, record); !strings.HasPrefix(text, home+"\n--continue\n") {
		t.Fatalf("started as:\n%s", text)
	}
}
