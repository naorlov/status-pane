package agents

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"pitwall/internal/state"
)

var notInProjectDirName = regexp.MustCompile(`[^A-Za-z0-9]`)

// LastClaudeSessionIn is the Claude Code session last written to in dir, which `claude --continue`
// would resume: Claude Code keeps a directory's transcripts in a folder named after its path.
func LastClaudeSessionIn(dir string) string {
	project := notInProjectDirName.ReplaceAllString(dir, "-")
	latest := lastWritten(globIn(filepath.Join(ClaudeProjectsDir(), project), "*.jsonl"))
	if latest == "" {
		return ""
	}
	return strings.TrimSuffix(filepath.Base(latest), ".jsonl")
}

// TmuxAgentSessionID is the session of the Claude Code running in another pane of this pane's tmux
// window, of several the one whose status was written last; "" outside tmux or when there is none.
func TmuxAgentSessionID() string {
	thisPane := os.Getenv("TMUX_PANE")
	if os.Getenv("TMUX") == "" || thisPane == "" {
		return ""
	}
	listed, err := exec.Command("tmux", "list-panes", "-t", thisPane, "-F", "#{pane_id} #{pane_pid}").Output()
	if err != nil {
		return ""
	}
	var panePIDs []int
	for _, line := range strings.Split(strings.TrimSpace(string(listed)), "\n") {
		id, pid, _ := strings.Cut(line, " ")
		if n, err := strconv.Atoi(pid); err == nil && id != thisPane {
			panePIDs = append(panePIDs, n)
		}
	}
	parents := processParents()
	var statusFiles []string
	for _, path := range globIn(ClaudeSessionsDir(), "*.json") {
		pid, err := strconv.Atoi(strings.TrimSuffix(filepath.Base(path), ".json"))
		if err != nil || !claudeProcessRunning(path) {
			continue
		}
		for _, panePID := range panePIDs {
			var record claudeProcessRecord
			readJSON(path, &record)
			if record.SessionID != "" && descendsFrom(pid, panePID, parents) {
				statusFiles = append(statusFiles, state.StatusFile(record.SessionID))
			}
		}
	}
	if len(statusFiles) == 0 {
		return ""
	}
	return strings.TrimSuffix(filepath.Base(lastWritten(statusFiles)), ".md")
}

// processParents maps each running process to its parent.
func processParents() map[int]int {
	listed, _ := exec.Command("ps", "-A", "-o", "pid=", "-o", "ppid=").Output()
	parents := map[int]int{}
	for _, line := range strings.Split(string(listed), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 {
			continue
		}
		pid, err1 := strconv.Atoi(fields[0])
		parent, err2 := strconv.Atoi(fields[1])
		if err1 == nil && err2 == nil {
			parents[pid] = parent
		}
	}
	return parents
}

// descendsFrom is whether pid is ancestor or one of its descendants.
func descendsFrom(pid, ancestor int, parents map[int]int) bool {
	for seen := 0; pid > 1 && seen < len(parents)+1; seen++ {
		if pid == ancestor {
			return true
		}
		pid = parents[pid]
	}
	return false
}
