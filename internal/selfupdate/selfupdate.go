// Package selfupdate keeps pitwall's own clone current: it looks for commits upstream, pulls them
// and builds again, and finds the other panes running from the same clone to restart them.
package selfupdate

import (
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"pitwall/internal/state"
)

// UpstreamStatus is how a clone of pitwall stands against its upstream, as of its last fetch.
type UpstreamStatus struct {
	Head string
	// Behind is how many commits the upstream has that HEAD lacks; Ahead, the other way round.
	Behind, Ahead int
	// Dirty is a clone with changes not committed.
	Dirty bool
}

// CanPull is a clone that install.sh's `git pull --ff-only` takes the new commits into, with
// nothing of the user's in the way.
func (c UpstreamStatus) CanPull() bool { return c.Behind > 0 && c.Ahead == 0 && !c.Dirty }

// Fetch fetches the clone's upstream, giving up after a minute.
func Fetch(clone string) error {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	return exec.CommandContext(ctx, "git", "-C", clone, "fetch", "-q").Run()
}

// Check is how the clone stands against what was last fetched of its upstream; ok is false when
// git can't say, as for a clone with no upstream.
func Check(clone string) (c UpstreamStatus, ok bool) {
	head, ok := state.Git(clone, "rev-parse", "HEAD")
	if !ok || head == "" {
		return UpstreamStatus{}, false
	}
	counts, ok := state.Git(clone, "rev-list", "--left-right", "--count", "HEAD...@{u}")
	ahead, behind, _ := strings.Cut(strings.TrimSpace(counts), "\t")
	if c.Ahead, ok = atoi(ahead, ok); !ok {
		return UpstreamStatus{}, false
	}
	if c.Behind, ok = atoi(behind, ok); !ok {
		return UpstreamStatus{}, false
	}
	changes, ok := state.Git(clone, "status", "--porcelain", "--untracked-files=no")
	c.Head, c.Dirty = strings.TrimSpace(head), !ok || strings.TrimSpace(changes) != ""
	return c, true
}

func atoi(text string, ok bool) (int, bool) {
	n, err := strconv.Atoi(text)
	return n, ok && err == nil
}

// Head is the commit the clone has checked out; "" when git can't say.
func Head(clone string) string {
	head, _ := state.Git(clone, "rev-parse", "HEAD")
	return strings.TrimSpace(head)
}

// Install runs install.sh from the clone, which pulls it and builds and installs pitwall again,
// with its output to out.
func Install(clone string, in io.Reader, out, errOut io.Writer) error {
	install := exec.Command("sh", filepath.Join(clone, "install.sh"))
	install.Env = append(os.Environ(), "PITWALL_CLONE_DIR="+clone)
	install.Stdin, install.Stdout, install.Stderr = in, out, errOut
	return install.Run()
}

// Build builds the binary again in the clone, as it is, and gives its output when it fails.
func Build(clone string) ([]byte, error) {
	build := exec.Command("go", "build", "-o", "build/pitwall", "./cmd/pitwall")
	build.Dir = clone
	return build.CombinedOutput()
}
