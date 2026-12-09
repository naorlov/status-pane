package agents

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestNewProcessPicksKimiOrClaudeBySessionID(t *testing.T) {
	testHome(t)
	if process, ok := NewProcess("session_44444444-4444-4444-4444-444444444444").(*KimiProcess); !ok || process.AgentName() != "Kimi" {
		t.Fatalf("NewProcess() of a Kimi session = %#v", process)
	}
	if process, ok := NewProcess("0b7c4a9e").(*ClaudeProcess); !ok || process.AgentName() != "Claude" {
		t.Fatalf("NewProcess() of a Claude session = %#v", process)
	}
}

func TestClaudeProcessFollowsItsRecordThroughClearAndExit(t *testing.T) {
	home := testHome(t)
	record := filepath.Join(home, ".claude", "sessions", fmt.Sprintf("%d.json", os.Getpid()))
	writeFile(t, filepath.Join(home, ".claude", "sessions", "1.json"), `{"pid": 1, "sessionId": "another", "status": "idle"}`)
	writeFile(t, record, fmt.Sprintf(`{"pid": %d, "sessionId": "test", "status": "busy"}`, os.Getpid()))
	process := NewProcess("test")
	process.Read()
	if process.State() != "" {
		t.Fatalf("state on the read that finds the record = %q", process.State())
	}
	process.Read()
	if process.State() != StateBusy {
		t.Fatalf("state = %q", process.State())
	}
	writeFile(t, record, `{"sessionId": "test", "status": "shell"}`)
	process.Read()
	if process.State() != StateBusy {
		t.Fatalf("state while a background shell runs = %q", process.State())
	}
	writeFile(t, record, `{"sessionId": "test", "status": "idle"}`)
	process.Read()
	if process.State() != StateIdle {
		t.Fatalf("state = %q", process.State())
	}
	writeFile(t, record, "")
	process.Read()
	if process.SessionID() != "test" || process.State() != StateIdle {
		t.Fatalf("a record caught mid-write moved the process: %q, %q", process.SessionID(), process.State())
	}
	writeFile(t, record, `{"sessionId": "cleared", "status": "waiting"}`)
	process.Read()
	if process.SessionID() != "cleared" || process.State() != StateWaiting {
		t.Fatalf("after /clear: %q, %q", process.SessionID(), process.State())
	}
	if err := os.Remove(record); err != nil {
		t.Fatal(err)
	}
	process.Read()
	if process.SessionID() != "cleared" || process.State() != "" {
		t.Fatalf("after the process exited: %q, %q", process.SessionID(), process.State())
	}
}

func TestClaudeProcessFollowsItsSessionToItsBackgroundJob(t *testing.T) {
	home := testHome(t)
	// Two processes that run: this one, and the one that started it.
	parked := filepath.Join(home, ".claude", "sessions", fmt.Sprintf("%d.json", os.Getpid()))
	job := filepath.Join(home, ".claude", "sessions", fmt.Sprintf("%d.json", os.Getppid()))
	writeFile(t, parked, `{"sessionId": "test", "status": "busy"}`)
	process := NewProcess("test")
	process.Read()
	writeFile(t, job, `{"sessionId": "job", "kind": "bg", "jobId": "j1", "status": "busy"}`)
	writeFile(t, parked, `{"sessionId": "test", "status": "idle", "parkedJobId": "j1"}`)
	process.Read()
	if process.SessionID() != "job" || process.State() != StateBusy {
		t.Fatalf("after parking: %q, %q", process.SessionID(), process.State())
	}
	writeFile(t, job, `{"sessionId": "job", "kind": "bg", "jobId": "j1", "status": "idle"}`)
	process.Read()
	if process.SessionID() != "job" || process.State() != StateIdle {
		t.Fatalf("the job's state: %q, %q", process.SessionID(), process.State())
	}
}

func TestClaudeProcessWithoutARecordHasNoState(t *testing.T) {
	testHome(t)
	process := NewProcess("test")
	process.Read()
	process.Read()
	if process.SessionID() != "test" || process.State() != "" {
		t.Fatalf("%q, %q", process.SessionID(), process.State())
	}
}

func TestKimiProcessReadsItsStateFromARealTranscript(t *testing.T) {
	home := testHome(t)
	recorded, err := os.ReadFile(filepath.Join("..", "..", "tests", "fixtures", "kimi-code-2.9.1", "wire.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	sessionID := "session_c092e50a-bff7-4cda-a354-68b0439cf84d"
	transcript := filepath.Join(writeKimiSession(t, home, sessionID, "Fixture", os.Getpid()), "agents", "main", "wire.jsonl")
	process := NewProcess(sessionID)
	writeFile(t, transcript, "")
	process.Read()
	if process.State() != StateIdle {
		t.Fatalf("state before the first prompt = %q", process.State())
	}
	// The state each record leaves the process in, as Kimi Code wrote them.
	want := map[string]string{"turn.prompt": StateBusy, "interaction.request": StateWaiting, "interaction.resolved": StateBusy, "turn.ended": StateIdle}
	seen := map[string]bool{}
	for line := range bytes.Lines(recorded) {
		var record struct {
			Type string `json:"type"`
		}
		json.Unmarshal(line, &record)
		half := len(line) / 2
		appendFile(t, transcript, string(line[:half]))
		before := process.State()
		process.Read()
		if process.State() != before {
			t.Fatalf("half a %s line changed the state from %q to %q", record.Type, before, process.State())
		}
		appendFile(t, transcript, string(line[half:]))
		process.Read()
		if state, ok := want[record.Type]; ok {
			seen[record.Type] = true
			if process.State() != state {
				t.Fatalf("state after %s = %q, want %q", record.Type, process.State(), state)
			}
		}
	}
	if len(seen) != len(want) {
		t.Fatalf("the transcript has only %v", seen)
	}
}

func TestKimiProcessFollowsItsPIDToANewSession(t *testing.T) {
	home := testHome(t)
	first, second := "session_11111111-1111-1111-1111-111111111111", "session_22222222-2222-2222-2222-222222222222"
	firstDir := writeKimiSession(t, home, first, "Log parser", os.Getpid())
	writeFile(t, filepath.Join(firstDir, "agents", "main", "wire.jsonl"), `{"type": "turn.prompt", "turnId": 1, "origin": {"kind": "user"}}`+"\n")
	process := NewProcess(first)
	process.Read()
	if process.SessionID() != first || process.State() != StateBusy {
		t.Fatalf("%q, %q", process.SessionID(), process.State())
	}
	// /new moves the process's presence file to the new session.
	secondDir := writeKimiSession(t, home, second, "Report", os.Getpid())
	writeFile(t, filepath.Join(secondDir, "agents", "main", "wire.jsonl"), `{"type": "turn.prompt"}`+"\n"+`{"type": "turn.ended"}`+"\n")
	presence, _ := filepath.Glob(filepath.Join(firstDir, "presence", "*.json"))
	for _, path := range presence {
		os.Remove(path)
	}
	process.Read()
	if process.SessionID() != second {
		t.Fatalf("session after /new = %q", process.SessionID())
	}
	process.Read()
	if process.State() != StateIdle {
		t.Fatalf("state in the new session = %q", process.State())
	}
	presence, _ = filepath.Glob(filepath.Join(secondDir, "presence", "*.json"))
	for _, path := range presence {
		os.Remove(path)
	}
	process.Read()
	if process.SessionID() != second || process.State() != "" {
		t.Fatalf("after the process exited: %q, %q", process.SessionID(), process.State())
	}
}

func TestStateWordsSayEachState(t *testing.T) {
	want := map[string]string{"busy": "working", "waiting": "waiting for your answer", "idle": "idle"}
	if len(StateWords) != len(want) {
		t.Fatalf("StateWords = %v", StateWords)
	}
	for state, words := range want {
		if StateWords[state] != words {
			t.Errorf("StateWords[%q] = %q, want %q", state, StateWords[state], words)
		}
	}
}

func TestAClaudeProcessThatCrashedHasNoState(t *testing.T) {
	home := testHome(t)
	claude := exec.Command("sleep", "60")
	if err := claude.Start(); err != nil {
		t.Fatal(err)
	}
	pid := claude.Process.Pid
	writeFile(t, filepath.Join(home, ".claude", "sessions", fmt.Sprintf("%d.json", pid)), fmt.Sprintf(`{"pid": %d, "sessionId": "test", "status": "busy"}`, pid))
	process := NewProcess("test")
	process.Read()
	process.Read()
	if process.State() != StateBusy {
		t.Fatalf("state while it runs = %q", process.State())
	}
	// A crash leaves the record behind.
	claude.Process.Kill()
	claude.Wait()
	process.Read()
	if process.State() != "" {
		t.Fatalf("state after the crash = %q", process.State())
	}
	process = NewProcess("test")
	process.Read()
	process.Read()
	if process.State() != "" {
		t.Fatalf("state found after the crash = %q", process.State())
	}
}

func TestClaudeProcessOfFollowsThePIDWhenItsSessionChanges(t *testing.T) {
	home := testHome(t)
	writeFile(t, filepath.Join(home, ".claude", "sessions", fmt.Sprintf("%d.json", os.Getpid())), `{"sessionId": "resumed-as-another", "status": "waiting"}`)
	process := ClaudeProcessOf("asked-for", os.Getpid())
	process.Read()
	process.Read()
	if process.SessionID() != "resumed-as-another" || process.State() != StateWaiting {
		t.Fatalf("followed %q, %q", process.SessionID(), process.State())
	}
}
