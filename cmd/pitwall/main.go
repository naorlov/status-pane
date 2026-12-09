// pitwall shows an agent session's live status beside it, and answers the agent's hooks.
package main

import (
	"cmp"
	"fmt"
	"io"
	"net/http"
	_ "net/http/pprof"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	tea "charm.land/bubbletea/v2"

	"pitwall/internal/agents"
	"pitwall/internal/hooks"
	"pitwall/internal/status"
	"pitwall/internal/ui"
)

const usage = `usage: pitwall [<session id> | --resume]
       pitwall update
       pitwall gate [--agent claude|kimi]
       pitwall start [--agent claude|kimi]
       pitwall inbox-wait <session id>
       pitwall status --progress|--stop-reasons

Shows an agent session's live status, plans, changes and ideas put off for later, and takes
requests for it. With no session id, inside Rex it follows the Claude Code or Kimi Code session
in another pane of its tab; in tmux, the Claude Code in another pane of
its window. With none beside it, it starts Claude Code itself, in the working directory, and
shows Claude's own screen in its Claude tab; Claude ends with the pane. Without claude on the
PATH, it follows the session whose status was written last.

  <session id>  follow that session: a Claude Code session id, or Kimi Code's session_<uuid>
  --resume      start Claude Code itself on the working directory's last session
  update        pull the clone and install again; open panes take the new code with /dev-update
  gate          the Stop, PreToolUse and PostToolUse hook
  start         the SessionStart hook
  inbox-wait    wait for requests queued in the pane, and print them
  status        print the progress line of the status on stdin, with --progress; with
                --stop-reasons, why a subagent may not stop with that file, a reason a line
  -h, --help    show this`

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	if len(args) == 0 {
		return view("", false)
	}
	switch args[0] {
	case "--resume":
		if len(args) == 1 {
			return view("", true)
		}
	case "-h", "--help":
		fmt.Println(usage)
		return 0
	case "update":
		if len(args) == 1 {
			return update()
		}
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
		if slices.Contains(args, "--stop-reasons") {
			text, _ := io.ReadAll(os.Stdin)
			for _, reason := range status.Parse(string(text)).SubagentStopReasons() {
				fmt.Println(reason)
			}
			return 0
		}
	default:
		if strings.HasPrefix(args[0], "-") {
			fmt.Fprintf(os.Stderr, "pitwall: unknown option %s\n\n%s\n", args[0], usage)
			return 2
		}
		if len(args) == 1 {
			return view(args[0], false)
		}
	}
	fmt.Fprintln(os.Stderr, usage)
	return 2
}

// view shows the session's pane; with no session id, that of the agent beside the pane, or else of a
// Claude Code the pane starts itself, on a session of its own or, resuming, the directory's last.
func view(sessionID string, resume bool) int {
	claude, adoptedPath, err := adoptedClaude()
	if err != nil {
		fmt.Fprintln(os.Stderr, "pitwall:", err)
		return 1
	}
	if claude != nil {
		defer claude.End()
		sessionID = strings.TrimSuffix(filepath.Base(adoptedPath), ".md")
	}
	if sessionID == "" && !resume {
		sessionID = cmp.Or(agents.RexAgentSessionID(), agents.TmuxAgentSessionID())
	}
	if _, err := exec.LookPath("claude"); claude == nil && sessionID == "" && (err == nil || resume) {
		dir, err := os.Getwd()
		if err == nil {
			claude, sessionID, err = startClaude("claude", dir, resume)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, "pitwall:", err)
			return 1
		}
		defer claude.End()
	}
	path, err := agents.StatusFileToShow(sessionID)
	if err != nil {
		fmt.Fprintln(os.Stderr, "pitwall:", err)
		return 1
	}
	if os.Getenv("REX_BLOCK") != "" {
		// Rex picks a pane's tab icon by the app id a program reports and has no pitwall
		// artwork, so the viewer borrows top's.
		fmt.Print("\x1b]7501;state=idle:app=top\x07")
	}
	var model *ui.Model
	if claude != nil {
		model = ui.NewWithClaude(path, claude)
	} else {
		model = ui.New(path)
	}
	// PITWALL_PPROF=localhost:6060 serves Go's profiles, for `go tool pprof http://localhost:6060/debug/pprof/profile`.
	if address := os.Getenv("PITWALL_PPROF"); address != "" {
		go http.ListenAndServe(address, nil)
	}
	program := tea.NewProgram(model)
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGUSR1)
	go func() {
		for range signals {
			program.Send(ui.DevUpdateMsg{})
		}
	}()
	// A terminal that hung up fails the last write, and has nobody left to tell.
	if _, err := program.Run(); err != nil && !ui.TerminalHungUp() {
		fmt.Fprintln(os.Stderr, "pitwall:", err)
		return 1
	}
	if err := model.RestartIfReloadRequested(); err != nil {
		fmt.Fprintln(os.Stderr, "pitwall: /dev-update:", err)
		return 1
	}
	return 0
}

// update runs install.sh from the clone the binary was built in, which pulls it and builds it again.
func update() int {
	clone := ui.CloneDir()
	if clone == "" {
		fmt.Fprintln(os.Stderr, "pitwall update: this binary was not built in a clone of pitwall")
		return 1
	}
	install := exec.Command("sh", filepath.Join(clone, "install.sh"))
	install.Env = append(os.Environ(), "PITWALL_CLONE_DIR="+clone)
	install.Stdin, install.Stdout, install.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := install.Run(); err != nil {
		return install.ProcessState.ExitCode()
	}
	fmt.Println("Panes already open run the new code after /dev-update.")
	return 0
}

func agentName(args []string) string {
	if i := slices.Index(args, "--agent"); i >= 0 && i+1 < len(args) {
		return args[i+1]
	}
	return "claude"
}
