package later

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func fixClock(t *testing.T) string {
	t.Helper()
	at := time.Date(2026, 12, 8, 12, 0, 0, 0, time.Local)
	now = func() time.Time { return at }
	t.Cleanup(func() { now = time.Now })
	return "2026-12-08-120000"
}

// writeIdeas writes the ideas as files of their own, a day apart, so they list in this order.
func writeIdeas(t *testing.T, dir string, ideas ...string) []string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	var files []string
	for n, idea := range ideas {
		file := filepath.Join(dir, fmt.Sprintf("2026-12-0%d-100000.md", n+1))
		writeFile(t, file, idea)
		files = append(files, file)
	}
	return files
}

func writeFile(t *testing.T, file, text string) {
	t.Helper()
	if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, file string) string {
	t.Helper()
	text, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

func exists(file string) bool {
	_, err := os.Stat(file)
	return err == nil
}

func TestIdeasDirIsInTheProjectOfTheReposMainWorktree(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	repo, worktree := filepath.Join(home, "repo"), filepath.Join(home, "worktree")
	for _, args := range [][]string{
		{"init", "-q", repo},
		{"-C", repo, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "Start"},
		{"-C", repo, "worktree", "add", "-q", worktree},
	} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	stateDir := filepath.Join(home, "state")
	want := filepath.Join(stateDir, strings.ReplaceAll(repo, "/", "-"), "later")
	for _, cwd := range []string{repo, worktree, filepath.Join(repo, ".git")} {
		if got := IdeasDir(stateDir, cwd); got != want {
			t.Errorf("IdeasDir(%q) = %q, want %q", cwd, got, want)
		}
	}
	outside := filepath.Join(home, "outside")
	os.Mkdir(outside, 0o755)
	if got := IdeasDir(stateDir, outside); got != filepath.Join(stateDir, strings.ReplaceAll(outside, "/", "-"), "later") {
		t.Errorf("outside a repo: %q", got)
	}
}

func TestIdeasDirIsUnknownWhileGitCantRunAndFoundOnceItCan(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(home, "repo")
	if out, err := exec.Command("git", "init", "-q", repo).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	cwd := filepath.Join(repo, "sub")
	os.Mkdir(cwd, 0o755)
	stateDir := filepath.Join(home, "state")
	path := os.Getenv("PATH")
	t.Setenv("PATH", filepath.Join(home, "no-git-here"))
	if got := IdeasDir(stateDir, cwd); got != "" {
		t.Errorf("IdeasDir while git can't run = %q", got)
	}
	t.Setenv("PATH", path)
	if got, want := IdeasDir(stateDir, cwd), filepath.Join(stateDir, strings.ReplaceAll(repo, "/", "-"), "later"); got != want {
		t.Errorf("IdeasDir once git runs = %q, want %q", got, want)
	}
}

func TestIdeaFilesAreTheMarkdownFilesInNameOrder(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"b.md", "a.md", ".typed-1", "notes.txt"} {
		writeFile(t, filepath.Join(dir, name), "x\n")
	}
	os.Mkdir(filepath.Join(dir, DroppedDirectory), 0o755)
	want := []string{filepath.Join(dir, "a.md"), filepath.Join(dir, "b.md")}
	if got := IdeaFiles(dir); !reflect.DeepEqual(got, want) {
		t.Errorf("got %q", got)
	}
	if got := IdeaFiles(filepath.Join(dir, "missing")); got != nil {
		t.Errorf("missing dir: %q", got)
	}
}

func TestMoveWithoutOverwritingLeavesWhatIsThere(t *testing.T) {
	dir := t.TempDir()
	source, taken, free := filepath.Join(dir, "source"), filepath.Join(dir, "taken"), filepath.Join(dir, "free")
	writeFile(t, source, "mine\n")
	writeFile(t, taken, "theirs\n")
	if moved, err := MoveWithoutOverwriting(source, taken); moved || err != nil {
		t.Fatalf("over a file: %v %v", moved, err)
	}
	if readFile(t, taken) != "theirs\n" || readFile(t, source) != "mine\n" {
		t.Error("a file was overwritten or lost")
	}
	if moved, err := MoveWithoutOverwriting(source, free); !moved || err != nil {
		t.Fatalf("to a free name: %v %v", moved, err)
	}
	if exists(source) || readFile(t, free) != "mine\n" {
		t.Error("not moved")
	}
	if _, err := MoveWithoutOverwriting(source, filepath.Join(dir, "again")); err == nil {
		t.Error("moving a missing file should fail")
	}
}

func TestMoveToUnusedNameTakesTheNameElseTheTime(t *testing.T) {
	stamp := fixClock(t)
	dir := t.TempDir()
	ideas := filepath.Join(dir, "ideas")
	for _, c := range []struct{ name, want string }{
		{"kept.md", "kept.md"},
		{"kept.md", stamp + ".md"},
		{"", stamp + "-2.md"},
		{"", stamp + "-3.md"},
	} {
		file := filepath.Join(dir, "draft")
		writeFile(t, file, c.want+"\n")
		got, err := MoveToUnusedName(file, ideas, c.name)
		if err != nil || got != filepath.Join(ideas, c.want) {
			t.Errorf("name %q: %q %v, want %q", c.name, got, err, c.want)
		}
		if readFile(t, filepath.Join(ideas, c.want)) != c.want+"\n" {
			t.Errorf("%q was overwritten", c.want)
		}
	}
}

func TestAddIdeaPutsEachInAFileOfItsOwn(t *testing.T) {
	stamp := fixClock(t)
	dir := filepath.Join(t.TempDir(), "ideas")
	first, err := AddIdea(dir, "Third idea")
	if err != nil {
		t.Fatal(err)
	}
	second, err := AddIdea(dir, "Fourth idea\n")
	if err != nil {
		t.Fatal(err)
	}
	if first != filepath.Join(dir, stamp+".md") || second != filepath.Join(dir, stamp+"-2.md") {
		t.Errorf("files %q %q", first, second)
	}
	if readFile(t, first) != "Third idea\n" || readFile(t, second) != "Fourth idea\n" {
		t.Error("texts not kept, each ending with a newline")
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 2 {
		t.Errorf("left behind: %v", entries)
	}
}

func TestDropIdeaMovesItToDroppedUnderItsName(t *testing.T) {
	stamp := fixClock(t)
	dir := t.TempDir()
	files := writeIdeas(t, dir, "First idea\n", "Second idea\n")
	if err := DropIdea(files[1]); err != nil {
		t.Fatal(err)
	}
	dropped := filepath.Join(dir, DroppedDirectory)
	if exists(files[1]) || readFile(t, filepath.Join(dropped, filepath.Base(files[1]))) != "Second idea\n" {
		t.Error("not moved to dropped/")
	}
	// Dropped again under the same name, it keeps the first one.
	writeFile(t, files[1], "Second again\n")
	if err := DropIdea(files[1]); err != nil {
		t.Fatal(err)
	}
	if readFile(t, filepath.Join(dropped, filepath.Base(files[1]))) != "Second idea\n" || readFile(t, filepath.Join(dropped, stamp+".md")) != "Second again\n" {
		t.Error("a dropped idea was overwritten")
	}
	if err := DropIdea(files[1]); err != nil {
		t.Errorf("dropping one already gone: %v", err)
	}
	if readFile(t, files[0]) != "First idea\n" {
		t.Error("another idea was touched")
	}
}

func TestDraftIdeaNamePathIsBesideTheDraft(t *testing.T) {
	if got := DraftIdeaNamePath("/s/x.plan.draft.1"); got != "/s/x.plan.draft.1.idea" {
		t.Errorf("got %q", got)
	}
}

func TestMoveLegacyPlanDraftsMovesThemIntoTheListOldestFirst(t *testing.T) {
	stamp := fixClock(t)
	project, ideas := t.TempDir(), filepath.Join(t.TempDir(), "ideas")
	stash := filepath.Join(project, LegacyPlanDraftsDirectory)
	os.Mkdir(stash, 0o755)
	for name, age := range map[string]time.Duration{"1.md": time.Hour, "2.md": 2 * time.Hour} {
		writeFile(t, filepath.Join(stash, name), "# Idea "+name+"\n")
		at := time.Now().Add(-age)
		os.Chtimes(filepath.Join(stash, name), at, at)
	}
	writeFile(t, filepath.Join(stash, ".last"), "2\n")
	if err := MoveLegacyPlanDrafts(project, ideas); err != nil {
		t.Fatal(err)
	}
	if readFile(t, filepath.Join(ideas, stamp+".md")) != "# Idea 2.md\n" || readFile(t, filepath.Join(ideas, stamp+"-2.md")) != "# Idea 1.md\n" {
		t.Error("not moved oldest first")
	}
	if got := IdeaFiles(stash); got != nil {
		t.Errorf("left in the stash: %q", got)
	}
	if err := MoveLegacyPlanDrafts(t.TempDir(), ideas); err != nil {
		t.Errorf("without a stash: %v", err)
	}
}

func TestEditorLinesShowAnIdeaAsABulletWithItsDetailsIndented(t *testing.T) {
	for text, want := range map[string][]string{
		"# First idea\n\nWith its details\n": {"- First idea", "", "  With its details"},
		"Second idea\n":                      {"- Second idea"},
		"\n  ## Title  \n\n  indented\n\n\n": {"- Title", "", "    indented"},
		"Title\r\nDetail\r\n":                {"- Title", "  Detail"},
		"#nospace\n":                         {"- #nospace"},
		"":                                   nil,
		"\n \n":                              nil,
	} {
		if got := IdeaEditorLines(text); !reflect.DeepEqual(got, want) {
			t.Errorf("IdeaEditorLines(%q) = %q, want %q", text, got, want)
		}
	}
}

func TestIdeaBlocksStartAtTheMargin(t *testing.T) {
	lines := []string{"", "  stray", "- First", "", "  detail", "- Second", "Third", "    deeper", ""}
	want := []IdeaBlock{{1, []string{"  stray"}}, {2, []string{"- First", "", "  detail"}}, {5, []string{"- Second"}}, {6, []string{"Third", "    deeper", ""}}}
	if got := IdeaBlocks(lines); !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v", got)
	}
}

func TestIdeaTextIsTheFileAnIdeaIsSavedAs(t *testing.T) {
	for _, c := range []struct {
		block []string
		want  string
	}{
		{[]string{"- First idea", "", "  With its details", ""}, "First idea\n\nWith its details\n"},
		{[]string{"- ", ""}, ""},
		{[]string{"-"}, ""},
		{[]string{"-x"}, "-x\n"},
		{[]string{"Typed at the margin", " one space", "    four"}, "Typed at the margin\none space\n  four\n"},
	} {
		if got := IdeaText(c.block); got != c.want {
			t.Errorf("IdeaText(%q) = %q, want %q", c.block, got, c.want)
		}
	}
	for _, text := range []string{"First idea\n\nWith its details\n", "Plain\n  indented\n"} {
		if got := IdeaText(IdeaEditorLines(text)); got != text {
			t.Errorf("round trip of %q: %q", text, got)
		}
	}
}

func TestDropIdeaTakesAStashedPlansFolderWithIt(t *testing.T) {
	fixClock(t)
	dir := t.TempDir()
	files := writeIdeas(t, dir, "Plan: Stashed · not reviewed\n")
	os.Mkdir(StashedPlanDir(files[0]), 0o755)
	writeFile(t, filepath.Join(StashedPlanDir(files[0]), StashedPlanFile), "# Stashed\n")
	if err := DropIdea(files[0]); err != nil {
		t.Fatal(err)
	}
	dropped := filepath.Join(dir, DroppedDirectory, filepath.Base(files[0]))
	if exists(StashedPlanDir(files[0])) || readFile(t, filepath.Join(StashedPlanDir(dropped), StashedPlanFile)) != "# Stashed\n" {
		t.Error("the stashed plan's folder isn't moved with its idea")
	}
}
