package hooks

import (
	"encoding/json"
	"fmt"
	"io"
	"os"

	"pitwall/internal/agents"
	"pitwall/internal/state"
)

const starterStatus = "# Goal\nNo goal yet: the agent sets it on its first reply.\n"

// Start is the SessionStart hook: it gives every new interactive session a status file, so the pane
// accepts requests from the first moment, and tells the agent to keep it. Kimi Code takes the text
// as JSON and fires the hook at a session's first prompt.
func Start(agent string, stdin io.Reader, stdout io.Writer) int {
	if agent != "kimi" && os.Getenv("CLAUDE_CODE_ENTRYPOINT") != "cli" {
		return 0
	}
	var input struct {
		SessionID string `json:"session_id"`
		Source    string `json:"source"`
	}
	if json.NewDecoder(stdin).Decode(&input) != nil || input.Source == "resume" || input.SessionID == "" {
		return 0
	}
	path := state.StatusFile(input.SessionID)
	os.MkdirAll(state.Dir(), 0o755)
	if !state.Exists(path) {
		os.WriteFile(path, []byte(starterStatus), 0o644)
	}
	if agent == "kimi" {
		agents.WriteJSON(stdout, map[string]any{"hookSpecificOutput": map[string]string{
			"additionalContext": fmt.Sprintf("This session, %s, has a live status file, %s, which the user can watch and type requests into with `pitwall %s`. "+
				"Keep it updated as the Live session status section of ~/.kimi-code/AGENTS.md describes, starting with your first reply: Read the file once, then write to that path.",
				input.SessionID, path, input.SessionID),
		}})
		return 0
	}
	fmt.Fprintf(stdout, "This session has a live status file, %s, which the user can watch and type requests into with `pitwall %s`. "+
		"Keep it updated as the Live session status section of ~/.claude/CLAUDE.md describes, starting with your first reply.\n", path, input.SessionID)
	return 0
}
