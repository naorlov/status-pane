package statesync

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"syscall"
	"testing"

	"pitwall/internal/projects"
	"pitwall/internal/state"
)

// machine is a state dir standing in for one machine's, under home as XDG_STATE_HOME.
type machine struct {
	t    *testing.T
	home string
}

func (m machine) dir() string { return filepath.Join(m.home, "pitwall") }

func (m machine) path(p string) string { return filepath.Join(m.dir(), filepath.FromSlash(p)) }

func (m machine) write(p, text string) {
	m.t.Helper()
	if err := os.MkdirAll(filepath.Dir(m.path(p)), 0o755); err != nil {
		m.t.Fatal(err)
	}
	if err := os.WriteFile(m.path(p), []byte(text), 0o644); err != nil {
		m.t.Fatal(err)
	}
}

func (m machine) read(p string) string {
	m.t.Helper()
	text, err := os.ReadFile(m.path(p))
	if err != nil {
		m.t.Fatal(err)
	}
	return string(text)
}

func (m machine) exists(p string) bool { return state.Exists(m.path(p)) }

func (m machine) sync() Outcome {
	m.t.Helper()
	outcome, err := Sync(m.dir())
	if err != nil {
		m.t.Fatalf("sync of %s: %v", m.home, err)
	}
	return outcome
}

// git runs git in the machine's state dir.
func (m machine) git(args ...string) string {
	m.t.Helper()
	output, err := exec.Command("git", append([]string{"-C", m.dir()}, args...)...).CombinedOutput()
	if err != nil {
		m.t.Fatalf("git %v: %v\n%s", args, err, output)
	}
	return strings.TrimSpace(string(output))
}

// files are the files of the state dir that sync, as the repo's last commit has them.
func (m machine) files() []string {
	return strings.Split(m.git("ls-tree", "-r", "--name-only", "HEAD"), "\n")
}

// TestMain keeps git off the user's own config, and counts every session's agent as running, so
// that it is told where its files went.
func TestMain(m *testing.M) {
	os.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	os.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	sessionRunning = func(string) bool { return true }
	os.Exit(m.Run())
}

func record(checkouts map[string][]string) string {
	text, _ := json.MarshalIndent(state.ProjectRecord{NamedFrom: "git@github.com:someone/app.git", Checkouts: checkouts}, "", "  ")
	return string(text) + "\n"
}

// twoMachines are a Mac and a box, with a bare repo standing in for the remote both reach: the Mac
// syncs first, then the box makes its state dir a repo and pulls the Mac's.
func twoMachines(t *testing.T) (mac, box machine, remote string) {
	t.Parallel()
	root := t.TempDir()
	remote = filepath.Join(root, "remote.git")
	if output, err := exec.Command("git", "init", "--quiet", "--bare", remote).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, output)
	}
	mac, box = machine{t, filepath.Join(root, "mac")}, machine{t, filepath.Join(root, "box")}
	mac.write("app/project.json", record(map[string][]string{"mac": {"~/app"}}))
	mac.write("app/later/2026-12-10-100000.md", "An idea from the Mac\n")
	mac.write("app/plans/cache.md", "# Cache, as the Mac has it\n")
	mac.write("app/plans/cache.owner", "mac-session\n")
	mac.write("app/mac-session/status.md", "# Goal\n")
	mac.write("app/mac-session/inbox", "a request\n")
	mac.write("app/plans/cache.rounds.json.writing", "{")
	mac.write("settings.json", `{"split_view":{"Plan":true}}`)
	mac.write("0123.md", "# A status from before session folders\n")
	mac.write("later.moved-to-desktop-2026-01-01/-Users-someone-app/1.md", "an idea moved away\n")
	if err := Init(mac.dir(), remote); err != nil {
		t.Fatal(err)
	}
	mac.sync()

	box.write("app/project.json", record(map[string][]string{"box": {"~/Work/app"}}))
	box.write("app/later/2026-12-10-110000.md", "An idea from the box\n")
	box.write("app/plans/cache.md", "# Cache, as the box has it\n")
	box.write("app/plans/cache.owner", "box-session\n")
	box.write("app/box-session/status.md", "# Goal\n")
	box.write("tools/artifacts/notes.md", "# Notes\n")
	if err := Init(box.dir(), remote); err != nil {
		t.Fatal(err)
	}
	box.sync()
	mac.sync()
	return mac, box, remote
}

func TestFirstSyncOnASecondMachineMergesBothStateDirs(t *testing.T) {
	mac, box, _ := twoMachines(t)
	want := []string{".gitignore", "app/later/2026-12-10-100000.md", "app/later/2026-12-10-110000.md",
		"app/plans/cache-2.md", "app/plans/cache-2.owner", "app/plans/cache.md", "app/plans/cache.owner",
		"app/project.json", "settings.json", "tools/artifacts/notes.md"}
	for _, m := range []machine{mac, box} {
		if got := m.files(); !slices.Equal(got, want) {
			t.Errorf("%s syncs %v, want %v", m.home, got, want)
		}
	}
	if box.read("app/plans/cache.md") != "# Cache, as the Mac has it\n" || box.read("app/plans/cache-2.md") != "# Cache, as the box has it\n" {
		t.Errorf("the plan both named cache: %q and %q", box.read("app/plans/cache.md"), box.read("app/plans/cache-2.md"))
	}
	if inbox := box.read("app/box-session/inbox"); !strings.Contains(inbox, box.path("app/plans/cache-2.md")) {
		t.Errorf("the box's session wasn't told where its plan went: %q", inbox)
	}
	if got := state.ReadProjectRecord(mac.path("app")).Checkouts; !reflect.DeepEqual(got, map[string][]string{"mac": {"~/app"}, "box": {"~/Work/app"}}) {
		t.Errorf("merged checkouts %v", got)
	}
	if !box.exists("settings.json") || !mac.exists("app/mac-session/inbox") || box.exists("app/mac-session") {
		t.Error("settings didn't sync, or a session's folder did")
	}
	if merges := mac.git("rev-list", "--min-parents=2", "origin/main"); merges != "" {
		t.Errorf("the remote's history isn't linear: merges %s", merges)
	}
	if last := ReadLastSync(box.dir()); last.SyncedAt.IsZero() || last.Error != "" {
		t.Errorf("the last sync: %+v", last)
	}
}

func TestEditsOnBothMachinesBetweenSyncsAreAllKept(t *testing.T) {
	mac, box, _ := twoMachines(t)
	mac.write("app/later/2026-12-10-100000.md", "An idea from the Mac, edited on the Mac\n")
	box.write("app/later/2026-12-10-100000.md", "An idea from the Mac, edited on the box\n")
	mac.write("app/plans/cache.md", "# Cache, edited on the Mac\n")
	box.write("app/plans/cache.md", "# Cache, edited on the box\n")
	box.write("app/plans/cache.rounds.json", `{"rounds":[]}`)
	mac.write("app/plans/2-mac.approved.md", "# Decided on the Mac\n")
	box.write("app/plans/2-box.rejected.md", "# Decided on the box\n")
	box.write("app/plans/2-box.rejected.owner", "box-session\n")
	mac.write("app/project.json", record(map[string][]string{"mac": {"~/app", "~/app2"}, "box": {"~/Work/app"}}))
	box.write("app/project.json", record(map[string][]string{"mac": {"~/app"}, "box": {"~/Work/app", "~/src/app"}}))
	mac.sync()
	outcome := box.sync()
	mac.sync()

	for _, m := range []machine{mac, box} {
		if !slices.Equal(m.files(), box.files()) {
			t.Fatalf("the machines differ: %v and %v", mac.files(), box.files())
		}
	}
	if box.read("app/later/2026-12-10-100000.md") != "An idea from the Mac, edited on the box\n" || box.read("app/later/2026-12-10-100000-2.md") != "An idea from the Mac, edited on the Mac\n" {
		t.Error("the idea edited on both isn't kept both ways")
	}
	if box.read("app/plans/cache.md") != "# Cache, edited on the box\n" || box.read("app/plans/cache.rounds.json") != `{"rounds":[]}` ||
		box.read("app/plans/cache-3.md") != "# Cache, edited on the Mac\n" || box.read("app/plans/cache-3.owner") != "mac-session\n" {
		t.Errorf("the plan edited on both isn't kept both ways: %v", box.files())
	}
	if !box.exists("app/plans/2-mac.approved.md") || !box.exists("app/plans/3-box.rejected.md") || !box.exists("app/plans/3-box.rejected.owner") || box.exists("app/plans/2-box.rejected.md") {
		t.Errorf("decided plans numbered alike: %v", box.files())
	}
	if want := map[string]string{"app/plans/2-box.rejected.md": "app/plans/3-box.rejected.md"}; !reflect.DeepEqual(outcome.MergeResult.Renumbered, want) {
		t.Errorf("renumbered %v", outcome.MergeResult.Renumbered)
	}
	if got := state.ReadProjectRecord(mac.path("app")).Checkouts; !reflect.DeepEqual(got, map[string][]string{"mac": {"~/app", "~/app2"}, "box": {"~/Work/app", "~/src/app"}}) {
		t.Errorf("merged checkouts %v", got)
	}
}

func TestAMachineThatCantReachTheRemoteKeepsCommittingAndPushesLater(t *testing.T) {
	mac, box, remote := twoMachines(t)
	box.git("remote", "set-url", "origin", filepath.Join(box.home, "nowhere.git"))
	box.write("app/later/2026-12-11-090000.md", "Filed offline\n")
	if _, err := Sync(box.dir()); err == nil || !strings.Contains(err.Error(), "couldn't reach the remote") {
		t.Fatalf("an offline sync: %v", err)
	}
	if !slices.Contains(box.files(), "app/later/2026-12-11-090000.md") {
		t.Error("the idea filed offline wasn't committed")
	}
	if last := ReadLastSync(box.dir()); last.FailedAt.IsZero() || !strings.Contains(last.Error, "couldn't reach the remote") || last.SyncedAt.IsZero() {
		t.Errorf("the last sync, offline: %+v", last)
	}
	box.write("app/later/2026-12-11-091000.md", "Filed offline, later\n")
	Sync(box.dir())
	mac.write("app/later/2026-12-11-092000.md", "Filed on the Mac meanwhile\n")
	mac.sync()
	box.git("remote", "set-url", "origin", remote)
	box.sync()
	mac.sync()
	for _, idea := range []string{"2026-12-11-090000.md", "2026-12-11-091000.md", "2026-12-11-092000.md"} {
		if !mac.exists("app/later/"+idea) || !box.exists("app/later/"+idea) {
			t.Errorf("%s isn't on both machines", idea)
		}
	}
	if last := ReadLastSync(box.dir()); last.Error != "" {
		t.Errorf("the last sync, back online: %+v", last)
	}
}

func TestAProjectMovedOnOneMachineIsMovedOnTheOther(t *testing.T) {
	mac, box, _ := twoMachines(t)
	box.write("app/later/2026-12-11-100000.md", "Filed on the box before the move reached it\n")
	box.write("app/plans/own.md", "# The box session's plan\n")
	box.write("app/plans/own.owner", "box-session\n")
	if _, err := projects.MoveProject(mac.path("app"), mac.path("renamed-app")); err != nil {
		t.Fatal(err)
	}
	mac.sync()
	outcome := box.sync()
	mac.sync()

	if box.read("app/moved-to") != "renamed-app\n" || !box.exists("app/box-session/status.md") {
		t.Error("the moved project's moved-to didn't arrive, or the box's session left it")
	}
	for _, p := range []string{"later/2026-12-11-100000.md", "plans/own.md", "later/2026-12-10-110000.md", "plans/cache.md"} {
		if box.exists("app/"+p) || !box.exists("renamed-app/"+p) || !mac.exists("renamed-app/"+p) {
			t.Errorf("%s didn't move on both machines", p)
		}
	}
	if got := state.ProjectDirOf(box.path("app/box-session/status.md")); got != box.path("renamed-app") {
		t.Errorf("the box session's project is %s", got)
	}
	if inbox := box.read("app/box-session/inbox"); !strings.Contains(inbox, box.path("renamed-app/plans/own.md")) {
		t.Errorf("the box's session wasn't told where its plan went: %q", inbox)
	}
	if len(outcome.ProjectMoves) == 0 {
		t.Error("the outcome doesn't say what the move moved here")
	}
}

func TestOneSyncRunsAtATime(t *testing.T) {
	mac, _, _ := twoMachines(t)
	lock, err := os.OpenFile(filepath.Join(mac.dir(), ".git", "pitwall-sync.lock"), os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	if _, err := Sync(mac.dir()); !errors.Is(err, ErrBusy) {
		t.Errorf("a sync while another runs: %v", err)
	}
}

func TestCheckingOutLeavesAFileWrittenSinceTheCommitAlone(t *testing.T) {
	mac, _, _ := twoMachines(t)
	r := newRepo(mac.dir())
	head := mac.git("rev-parse", "HEAD")
	mac.write("app/later/2026-12-10-100000.md", "Changed on the remote\n")
	mac.git("add", "--all")
	tree := mac.git("write-tree")
	next := mac.git("-c", "user.name=t", "-c", "user.email=t@t", "commit-tree", tree, "-p", head, "-m", "next")
	mac.git("reset", "--quiet", head)
	mac.write("app/later/2026-12-10-100000.md", "Written by a pane during the sync\n")
	if err := r.checkout(head, next); err == nil {
		t.Fatal("checkout overwrote a file written since the commit")
	}
	if mac.read("app/later/2026-12-10-100000.md") != "Written by a pane during the sync\n" || mac.git("rev-parse", "HEAD") != head {
		t.Error("a refused checkout changed the file or the branch")
	}
}

func TestSyncingAStateDirThatIsntARepoSaysHowToMakeIt(t *testing.T) {
	t.Parallel()
	if _, err := Sync(t.TempDir()); !errors.Is(err, ErrNotARepo) {
		t.Errorf("got %v", err)
	}
}
