package agents

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"pitwall/internal/state"
)

// runRex runs the rex CLI and gives what it prints; tests swap it for canned output.
var runRex = func(args ...string) []byte {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	output, _ := exec.CommandContext(ctx, "rex", args...).Output()
	return output
}

// runRexJSON decodes what rex prints for args into value, which stays as it was when rex fails.
func runRexJSON(value any, args ...string) {
	json.Unmarshal(runRex(args...), value)
}

// RexAgentSessionID is the session of the Claude Code or Kimi Code running in another pane of this
// pane's Rex tab, or else of its Rex session; "" outside Rex or when there is none. Of several, the
// one whose status was written last. Kimi Code is found by its pid alone, not by name: the npm
// install's process names itself kimi-code.
func RexAgentSessionID() string {
	if os.Getenv("REX_BLOCK") == "" {
		return ""
	}
	var thisPane struct {
		BlockID   string `json:"block_id"`
		WindowID  string `json:"window_id"`
		SessionID string `json:"session_id"`
	}
	runRexJSON(&thisPane, "whoami", "--json")
	for _, scope := range [][]string{{"--window", thisPane.WindowID}, {"--session", thisPane.SessionID}} {
		var listed struct {
			Blocks []struct {
				BlockID string `json:"block_id"`
			} `json:"blocks"`
		}
		runRexJSON(&listed, "block", "ls", scope[0], scope[1], "--json", "--short=false")
		var statusFiles []string
		for _, block := range listed.Blocks {
			if block.BlockID == thisPane.BlockID {
				continue
			}
			if sessionID := agentSessionInRexBlock(block.BlockID); sessionID != "" {
				statusFiles = append(statusFiles, state.StatusFile(sessionID))
			}
		}
		if len(statusFiles) > 0 {
			return strings.TrimSuffix(filepath.Base(lastWritten(statusFiles)), ".md")
		}
	}
	return ""
}

func agentSessionInRexBlock(blockID string) string {
	var process struct {
		Foreground struct {
			PID   int    `json:"pid"`
			Argv0 string `json:"argv0"`
		} `json:"foreground"`
	}
	runRexJSON(&process, "block", "call", "--block", blockID, "process")
	pid := process.Foreground.PID
	if pid <= 0 {
		return ""
	}
	if process.Foreground.Argv0 == "claude" {
		var record claudeProcessRecord
		readJSON(filepath.Join(ClaudeSessionsDir(), fmt.Sprintf("%d.json", pid)), &record)
		if record.SessionID != "" {
			return record.SessionID
		}
	}
	return KimiSessionOfPID(pid)
}

// lastWritten is the file modified last, the first of several modified at once; one missing counts as oldest.
func lastWritten(paths []string) string {
	latest, latestTime := "", time.Time{}
	for i, path := range paths {
		var modified time.Time
		if info, err := os.Stat(path); err == nil {
			modified = info.ModTime()
		}
		if i == 0 || modified.After(latestTime) {
			latest, latestTime = path, modified
		}
	}
	return latest
}

// StatusFileToShow is the status file the viewer shows: the given session's, else inside Rex that of the
// agent in another pane of its tab or Rex session, else the status written last.
func StatusFileToShow(sessionID string) (string, error) {
	if sessionID != "" {
		return state.StatusFile(sessionID), nil
	}
	if sessionID := RexAgentSessionID(); sessionID != "" {
		return state.StatusFile(sessionID), nil
	}
	if latest := lastWritten(globIn(state.Dir(), "*.md")); latest != "" {
		return latest, nil
	}
	return "", fmt.Errorf("no status file in %s yet", state.Dir())
}
