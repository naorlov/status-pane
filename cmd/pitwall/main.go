// pitwall shows an agent session's live status beside it, and answers the agent's hooks.
package main

import (
	"fmt"
	"io"
	"os"
	"slices"

	"pitwall/internal/agents"
	"pitwall/internal/hooks"
	"pitwall/internal/status"
)

const usage = `usage: pitwall [session id]
       pitwall gate [--agent claude|kimi]   the Stop, PreToolUse and PostToolUse hook
       pitwall start [--agent claude|kimi]  the SessionStart hook
       pitwall inbox-wait <session id>      waits for requests queued in the pane, and prints them
       pitwall status --progress            the progress line of the status on stdin`

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, usage)
		return 2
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
	}
	fmt.Fprintln(os.Stderr, usage)
	return 2
}

func agentName(args []string) string {
	if i := slices.Index(args, "--agent"); i >= 0 && i+1 < len(args) {
		return args[i+1]
	}
	return "claude"
}
