package agents

import (
	"path/filepath"
	"regexp"
	"strings"
)

var projectDirNameUnsafe = regexp.MustCompile(`[^A-Za-z0-9]`)

// LastClaudeSessionIn is the Claude Code session last written to in dir, which `claude --continue`
// would resume: Claude Code keeps a directory's transcripts in a folder named after its path.
func LastClaudeSessionIn(dir string) string {
	project := projectDirNameUnsafe.ReplaceAllString(dir, "-")
	latest := lastWritten(globIn(filepath.Join(ClaudeProjectsDir(), project), "*.jsonl"))
	if latest == "" {
		return ""
	}
	return strings.TrimSuffix(filepath.Base(latest), ".jsonl")
}
