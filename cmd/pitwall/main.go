// pitwall shows an agent session's live status beside it, and answers the agent's hooks.
package main

import (
	"fmt"
	"os"
)

const usage = `usage: pitwall [session id]
       pitwall gate [--agent claude|kimi]   the Stop, PreToolUse and PostToolUse hook
       pitwall start [--agent claude|kimi]  the SessionStart hook
       pitwall status --progress            the progress line of the status on stdin`

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "-h", "--help":
			fmt.Println(usage)
			return
		}
	}
	fmt.Fprintln(os.Stderr, usage)
	os.Exit(2)
}
