package changes

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// TestMain keeps every git and jj the tests start, the package's own included, off the repo the
// tests run in and off the user's configuration: git exports GIT_DIR inside a hook or a linked
// worktree, which would send a `git -C <temp dir>` to the wrong repo.
func TestMain(m *testing.M) {
	for _, name := range []string{
		"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES",
		"GIT_COMMON_DIR", "GIT_NAMESPACE", "GIT_PREFIX", "GIT_CEILING_DIRECTORIES", "GIT_CONFIG", "GIT_CONFIG_PARAMETERS",
		"GIT_CONFIG_COUNT", "GIT_AUTHOR_DATE", "GIT_COMMITTER_DATE", "XDG_STATE_HOME", "KIMI_CODE_HOME", "PITWALL_DIFF",
	} {
		os.Unsetenv(name)
	}
	config, err := os.MkdirTemp("", "changes-test-config-")
	if err != nil {
		panic(err)
	}
	jjConfig := filepath.Join(config, "jj.toml")
	if err := os.WriteFile(jjConfig, nil, 0o644); err != nil {
		panic(err)
	}
	for name, value := range map[string]string{
		"GIT_CONFIG_GLOBAL": os.DevNull, "GIT_CONFIG_NOSYSTEM": "1",
		"GIT_AUTHOR_NAME": "t", "GIT_AUTHOR_EMAIL": "t@t", "GIT_COMMITTER_NAME": "t", "GIT_COMMITTER_EMAIL": "t@t",
		"JJ_CONFIG": jjConfig, "JJ_USER": "t", "JJ_EMAIL": "t@t",
	} {
		os.Setenv(name, value)
	}
	code := m.Run()
	os.RemoveAll(config)
	os.Exit(code)
}

// tempDir is a temporary directory by the path git reports for it, symlinks resolved.
func tempDir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

type testRepo struct {
	t    *testing.T
	root string
}

// newRepo is an empty repo at dir whose first branch is branch.
func newRepo(t *testing.T, dir, branch string) *testRepo {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	repo := &testRepo{t, dir}
	repo.git("-c", "init.defaultBranch="+branch, "init", "-q")
	return repo
}

func (r *testRepo) git(args ...string) string {
	r.t.Helper()
	return r.gitWith(nil, args...)
}

func (r *testRepo) gitWith(env []string, args ...string) string {
	r.t.Helper()
	cmd := exec.Command("git", append([]string{"-C", r.root}, args...)...)
	cmd.Env = append(os.Environ(), env...)
	output, err := cmd.Output()
	if err != nil {
		stderr := ""
		if exitError, ok := err.(*exec.ExitError); ok {
			stderr = string(exitError.Stderr)
		}
		r.t.Fatalf("git %v: %v\n%s", args, err, stderr)
	}
	return string(output)
}

func (r *testRepo) write(path, content string) {
	r.t.Helper()
	writeFile(r.t, filepath.Join(r.root, path), content)
}

func (r *testRepo) path(path string) string { return filepath.Join(r.root, path) }

// commit commits every change and returns its full hash.
func (r *testRepo) commit(message string, env ...string) string {
	r.t.Helper()
	r.git("add", "-A")
	r.gitWith(env, "commit", "-q", "-m", message)
	return r.head()
}

func (r *testRepo) head() string {
	r.t.Helper()
	return strings.TrimSpace(r.git("rev-parse", "HEAD"))
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func writeJSONLines(t *testing.T, path string, records ...any) {
	t.Helper()
	var text strings.Builder
	for _, record := range records {
		line, err := json.Marshal(record)
		if err != nil {
			t.Fatal(err)
		}
		text.Write(line)
		text.WriteByte('\n')
	}
	writeFile(t, path, text.String())
}

type fixture struct {
	home       string
	dirs       Dirs
	statusFile string
}

// newFixture is a home with pitwall's state dir and Claude Code's projects dir, set as $HOME.
func newFixture(t *testing.T) fixture {
	home := tempDir(t)
	t.Setenv("HOME", home)
	dirs := Dirs{
		State:          filepath.Join(home, ".local", "state", "pitwall"),
		ClaudeProjects: filepath.Join(home, ".claude", "projects"),
		KimiHome:       filepath.Join(home, ".kimi-code"),
	}
	if err := os.MkdirAll(dirs.State, 0o755); err != nil {
		t.Fatal(err)
	}
	return fixture{home, dirs, filepath.Join(dirs.State, "test.md")}
}

func toolUse(name, filePath string) map[string]any {
	return map[string]any{"type": "tool_use", "name": name, "input": map[string]any{"file_path": filePath}}
}

func (f fixture) writeTranscript(t *testing.T, records ...any) {
	t.Helper()
	writeJSONLines(t, filepath.Join(f.dirs.ClaudeProjects, "p", "test.jsonl"), records...)
}

func (f fixture) writeStarts(t *testing.T, starts map[string]string) {
	t.Helper()
	if err := writeJSON(withSuffix(f.statusFile, ".repos"), starts); err != nil {
		t.Fatal(err)
	}
}

// sessionWithChanges is a repo with a commit from before the session, one made in it, an edit and
// a new file, and an untracked file the session didn't write; the session's transcript, and the
// short hash of the session's commit, as tests/test_viewer.py's session_with_changes builds them.
func sessionWithChanges(t *testing.T, f fixture, subject string) (repo *testRepo, start, sessionCommit string) {
	t.Helper()
	repo = newRepo(t, filepath.Join(f.home, "repo"), "main")
	repo.write("parser.py", "one\n")
	start = repo.commit("Before the session")
	repo.write("parser.py", "one\ntwo\n")
	repo.commit(subject)
	sessionCommit = strings.TrimSpace(repo.git("rev-parse", "--short", "HEAD"))
	repo.write("parser.py", "one\ntwo\nthree\n")
	repo.write("tests/notes.md", "notes\n")
	repo.write("scratch.txt", "not the session's\n")
	f.writeStarts(t, map[string]string{repo.root: start})
	f.writeTranscript(t, map[string]any{
		"cwd": repo.root, "timestamp": "2026-12-07T10:00:00Z",
		"message": map[string]any{"content": []any{toolUse("Edit", repo.path("parser.py")), toolUse("Write", repo.path("tests/notes.md"))}},
	})
	return repo, start, sessionCommit
}

// sessionWithTwoHunks is a repo whose a.py changed in two places far apart and a new b.py, as
// tests/test_viewer.py's session_with_two_hunks builds them.
func sessionWithTwoHunks(t *testing.T, f fixture) *testRepo {
	t.Helper()
	repo := newRepo(t, filepath.Join(f.home, "repo"), "main")
	lines := make([]string, 30)
	for i := range lines {
		lines[i] = "line " + strconv.Itoa(i+1) + "\n"
	}
	repo.write("a.py", strings.Join(lines, ""))
	f.writeStarts(t, map[string]string{repo.root: repo.commit("Before the session")})
	lines[2], lines[24] = "early change\n", "late change\n"
	repo.write("a.py", strings.Join(lines, ""))
	repo.write("b.py", "new file\n")
	f.writeTranscript(t, map[string]any{
		"cwd": repo.root, "timestamp": "2026-12-07T10:00:00Z",
		"message": map[string]any{"content": []any{toolUse("Write", repo.path("a.py")), toolUse("Write", repo.path("b.py"))}},
	})
	return repo
}

func fileNamed(t *testing.T, files []*ScopedFile, path string) *ScopedFile {
	t.Helper()
	for _, file := range files {
		if file.Path == path {
			return file
		}
	}
	t.Fatalf("no %s among %v", path, files)
	return nil
}
