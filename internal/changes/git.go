// Package changes reads what an agent session changed, from git, jj and the session's transcript,
// and builds the documents the viewer's Changes tab shows.
package changes

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"time"
)

// Glue joins a line's +/− counts to each other and to their ·, so wrapping never splits them.
const Glue = "\u00a0"

// Git is what git prints for args in root, read as Python reads a subprocess's text; empty when it
// fails to run or takes over 5 seconds.
func Git(root string, args ...string) string {
	return universalNewlines(gitVerbatim(root, args...))
}

// gitVerbatim is Git with the line ends kept as git printed them, for a file's own text.
func gitVerbatim(root string, args ...string) string {
	return runGit(root, "", 5*time.Second, args...)
}

func runGit(root, input string, timeout time.Duration, args ...string) string {
	output, _, _ := run(root, input, timeout, "git", append([]string{"-C", root}, args...)...)
	return output
}

// run is what the command prints, and its exit code; ok is false when it could not run or timed
// out, and the output then empty.
func run(dir, input string, timeout time.Duration, name string, args ...string) (output string, exitCode int, ok bool) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	if input != "" {
		cmd.Stdin = strings.NewReader(input)
	}
	cmd.WaitDelay = time.Second
	stdout, err := cmd.Output()
	var exitError *exec.ExitError
	if ctx.Err() != nil || err != nil && !errors.As(err, &exitError) {
		return "", 0, false
	}
	return string(stdout), cmd.ProcessState.ExitCode(), true
}

type ChangedFile struct {
	Path    string
	Added   string
	Removed string
}

func (f ChangedFile) Counts() string { return counts(f.Added, f.Removed) }

type Commit struct {
	Hash    string
	Subject string
	Files   []ChangedFile
}

type RepoChanges struct {
	Root        string
	Uncommitted []ChangedFile
	Commits     []Commit
	// Every file changed since the session's start, or since its review, diffed from Base of each.
	FilesSinceReview []*ScopedFile
	// Every file that differs from where HEAD forked from the base branch, as a pull request shows it.
	BranchFiles []*ScopedFile
}

// FileKey names a file in a repo, or a directory, whose path then ends with /, or with path "" the repo.
type FileKey struct {
	Root string
	Path string
}

func (k FileKey) IsFile() bool { return k.Path != "" && !strings.HasSuffix(k.Path, "/") }

// IsUnder is whether the file or directory is in the directory or repo, and not it.
func (k FileKey) IsUnder(folder FileKey) bool {
	return k != folder && k.Root == folder.Root && strings.HasPrefix(k.Path, folder.Path)
}

// ScopedFile is a file of the Changes tab: its counts, and what its diff starts from.
type ScopedFile struct {
	Root    string
	Path    string
	Added   string
	Removed string
	// A commit or blob to diff the file on disk against; "" for a file that is new since then.
	Base string
	// The commit to diff the file in Base against, in place of the file on disk; "" for the file on disk.
	Source string
	// Whether its version on disk has been reviewed with Ctrl+Y; false once it changes again.
	Reviewed bool
	// Whether it was ever reviewed, so a later change can be marked as new since the review.
	EverReviewed bool
}

func (f *ScopedFile) Key() FileKey   { return FileKey{f.Root, f.Path} }
func (f *ScopedFile) Counts() string { return counts(f.Added, f.Removed) }
func (f *ScopedFile) isNew() bool    { return f.Added == "new" }
func counts(added, removed string) string {
	switch added {
	case "new":
		return "new"
	case "-":
		return "binary"
	}
	return "+" + added + Glue + "−" + removed
}

// Scope is which of the session's changes the Changes tab shows.
type Scope string

const (
	ScopeSinceReview Scope = "since_review"
	ScopeUncommitted Scope = "uncommitted"
	ScopeCommits     Scope = "commits"
	ScopeBranch      Scope = "branch"
)

// Scopes is the order Ctrl+S goes through the scopes in.
var Scopes = []Scope{ScopeSinceReview, ScopeUncommitted, ScopeCommits, ScopeBranch}

func (s Scope) Title() string {
	return map[Scope]string{ScopeSinceReview: "Since review", ScopeUncommitted: "Uncommitted", ScopeCommits: "Commits", ScopeBranch: "Branch"}[s]
}

// DefaultBaseBranches is what the Branch scope compares a repo with when /base hasn't named a ref,
// the first the repo has.
var DefaultBaseBranches = []string{"main", "master"}

// numstatFiles is the files of git --numstat output; a binary file counts as -.
func numstatFiles(output string) []ChangedFile {
	var found []ChangedFile
	for _, row := range splitLines(output, false) {
		if parts := strings.Split(row, "\t"); len(parts) == 3 {
			found = append(found, ChangedFile{Path: parts[2], Added: parts[0], Removed: parts[1]})
		}
	}
	return found
}
