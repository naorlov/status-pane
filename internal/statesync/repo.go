// Package statesync shares what the state dir keeps per project, its Later lists, plans and
// artifacts, and the panes' settings, between machines: the state dir is the working tree of a git
// repo, and `pitwall sync` commits, pulls and pushes it.
package statesync

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"pitwall/internal/state"
)

// Branch is the one branch the state repo has, on every machine and the remote.
const Branch = "main"

// ignoreRules are the state repo's .gitignore: everything is ignored but what this lets in, which
// is all of the state dir that leaves the machine.
const ignoreRules = `# pitwall sync writes this file: what it lets in is all of the state dir that leaves this machine.
/*
!/.gitignore
!/settings.json
!/*/
/*/*
!/*/project.json
!/*/moved-to
!/*/later/
!/*/plans/
!/*/artifacts/
/later.moved-to-*/
*.writing
.typed-*
.DS_Store
`

// ErrNotARepo is what syncing a state dir that isn't a repo yet fails with.
var ErrNotARepo = errors.New("the state dir isn't a git repo yet: run pitwall sync init <remote> first")

// IsRepo is whether the state dir is a repo's working tree.
func IsRepo(stateDir string) bool {
	info, err := os.Stat(filepath.Join(stateDir, ".git"))
	return err == nil && info.IsDir()
}

// repo runs git in the state dir, as no hook, signing key or terminal prompt of the user's can stop
// a sync run from a timer.
type repo struct {
	dir string
	env []string
}

func newRepo(stateDir string) repo {
	r := repo{dir: stateDir, env: []string{"GIT_TERMINAL_PROMPT=0"}}
	if os.Getenv("GIT_SSH_COMMAND") == "" && os.Getenv("GIT_SSH") == "" {
		if configured, _ := r.git(nil, "config", "--get", "core.sshCommand"); configured == "" {
			r.env = append(r.env, "GIT_SSH_COMMAND=ssh -o BatchMode=yes -o ConnectTimeout=20")
		}
	}
	return r
}

// git is what git prints for args, trimmed; its error says what git said on stderr.
func (r repo) git(stdin []byte, args ...string) (string, error) {
	output, err := r.run(stdin, args...)
	return strings.TrimSpace(string(output)), err
}

// run is what git prints for args, as it prints it.
func (r repo) run(stdin []byte, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	host := state.Hostname()
	flags := []string{"-c", "commit.gpgsign=false", "-c", "core.hooksPath=/dev/null", "-c", "user.name=" + host, "-c", "user.email=pitwall@" + host}
	command := exec.CommandContext(ctx, "git", append(flags, args...)...)
	command.Dir = r.dir
	command.Env = append(os.Environ(), r.env...)
	if stdin != nil {
		command.Stdin = bytes.NewReader(stdin)
	}
	var stdout, stderr bytes.Buffer
	command.Stdout, command.Stderr = &stdout, &stderr
	if err := command.Run(); err != nil {
		message := strings.TrimSpace(stderr.String())
		if message == "" {
			message = err.Error()
		}
		return stdout.Bytes(), fmt.Errorf("git %s: %s", args[0], message)
	}
	return stdout.Bytes(), nil
}

// Init makes the state dir a repo, with origin as its remote, unless it is one; then it sets origin.
func Init(stateDir, origin string) error {
	if err := os.MkdirAll(stateDir, 0o755); err != nil {
		return err
	}
	r := repo{dir: stateDir}
	if !IsRepo(stateDir) {
		if _, err := r.git(nil, "init", "--quiet", "--initial-branch="+Branch); err != nil {
			return err
		}
	}
	if err := writeIgnoreRules(stateDir); err != nil {
		return err
	}
	if _, err := r.git(nil, "remote", "set-url", "origin", origin); err != nil {
		_, err = r.git(nil, "remote", "add", "origin", origin)
		return err
	}
	return nil
}

func writeIgnoreRules(stateDir string) error {
	file := filepath.Join(stateDir, ".gitignore")
	if text, err := os.ReadFile(file); err == nil && string(text) == ignoreRules {
		return nil
	}
	return os.WriteFile(file, []byte(ignoreRules), 0o644)
}
