// pitwall shows an agent session's live status beside it, and answers the agent's hooks.
package main

import (
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"pitwall/internal/agents"
	"pitwall/internal/hooks"
	"pitwall/internal/status"
	"pitwall/internal/ui"
)

const usage = `usage: pitwall [<session id>]
       pitwall gate [--agent claude|kimi]
       pitwall start [--agent claude|kimi]
       pitwall inbox-wait <session id>
       pitwall status --progress

Shows an agent session's live status, plans, changes and ideas put off for later, and takes
requests for it. With no session id, inside Rex it follows the Claude Code or Kimi Code session
in another pane of its tab, else of its Rex session; outside Rex, the session whose status was
written last.

  <session id>  follow that session: a Claude Code session id, or Kimi Code's session_<uuid>
  gate          the Stop, PreToolUse and PostToolUse hook
  start         the SessionStart hook
  inbox-wait    wait for requests queued in the pane, and print them
  status        print the progress line of the status on stdin, with --progress
  -h, --help    show this`

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	if len(args) == 0 {
		return view("")
	}
	switch args[0] {
	case "-h", "--help":
		fmt.Println(usage)
		return 0
	case "gate":
		agent, ok := agents.ByName(agentName(args))
		if !ok {
			fmt.Fprintf(os.Stderr, "pitwall gate: no agent named %q\n", agentName(args))
			return 2
		}
		return hooks.Gate(agent, os.Stdin, os.Stdout, os.Stderr)
	case "start":
		return hooks.Start(agentName(args), os.Stdin, os.Stdout)
	case "inbox-wait":
		if len(args) == 2 {
			return hooks.InboxWait(args[1], os.Stdout)
		}
	case "status":
		if slices.Contains(args, "--progress") {
			text, _ := io.ReadAll(os.Stdin)
			fmt.Println(status.Parse(string(text)).Progress())
			return 0
		}
	default:
		if strings.HasPrefix(args[0], "-") {
			fmt.Fprintf(os.Stderr, "pitwall: unknown option %s\n\n%s\n", args[0], usage)
			return 2
		}
		if len(args) == 1 {
			return view(args[0])
		}
	}
	fmt.Fprintln(os.Stderr, usage)
	return 2
}

func view(sessionID string) int {
	path, err := agents.StatusFileToShow(sessionID)
	if err != nil {
		fmt.Fprintln(os.Stderr, "pitwall:", err)
		return 1
	}
	model := ui.New(path)
	// A terminal that hung up fails the last write, and has nobody left to tell.
	if _, err := tea.NewProgram(model).Run(); err != nil && !ui.TerminalHungUp() {
		fmt.Fprintln(os.Stderr, "pitwall:", err)
		return 1
	}
	if err := model.RestartIfReloadRequested(); err != nil {
		fmt.Fprintln(os.Stderr, "pitwall: /dev-update:", err)
		return 1
	}
	return 0
}

func agentName(args []string) string {
	if i := slices.Index(args, "--agent"); i >= 0 && i+1 < len(args) {
		return args[i+1]
	}
	return "claude"
}
