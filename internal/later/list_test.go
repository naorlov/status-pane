package later

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func openList(t *testing.T, dir string) (*List, []string) {
	t.Helper()
	list := NewList(dir)
	lines, _ := list.Read("", 0, 0)
	return list, lines
}

func save(t *testing.T, list *List, lines []string) {
	t.Helper()
	if err := list.Save(lines); err != nil {
		t.Fatal(err)
	}
}

// backdate sets the files' times back, so a rewrite of one shows in its time.
func backdate(t *testing.T, files ...string) map[string]time.Time {
	t.Helper()
	times := map[string]time.Time{}
	at := time.Now().Add(-time.Hour).Truncate(time.Second)
	for _, file := range files {
		if err := os.Chtimes(file, at, at); err != nil {
			t.Fatal(err)
		}
		times[file] = at
	}
	return times
}

func assertUnchanged(t *testing.T, times map[string]time.Time) {
	t.Helper()
	for file, at := range times {
		if info, err := os.Stat(file); err != nil || !info.ModTime().Equal(at) {
			t.Errorf("%s was rewritten or moved", filepath.Base(file))
		}
	}
}

func TestReadShowsEachIdeaAsABulletWithAnEmptyLineAfterThem(t *testing.T) {
	dir := t.TempDir()
	writeIdeas(t, dir, "# First idea\n\nWith its details\n", "\n\n", "Second idea\n")
	list := NewList(dir)
	lines, caret := list.Read("", 0, 0)
	if want := []string{"- First idea", "", "  With its details", "- Second idea", ""}; !reflect.DeepEqual(lines, want) {
		t.Errorf("lines %q", lines)
	}
	if caret != (Caret{4, 0}) {
		t.Errorf("caret %v", caret)
	}
	if lines, caret := NewList(filepath.Join(dir, "missing")).Read("", 0, 0); !reflect.DeepEqual(lines, []string{""}) || caret != (Caret{0, 0}) {
		t.Errorf("no ideas: %q %v", lines, caret)
	}
}

func TestReadPutsTheCaretInTheIdeaOfCaretFile(t *testing.T) {
	dir := t.TempDir()
	files := writeIdeas(t, dir, "First\n", "Second\nwith details\nand more\n")
	list := NewList(dir)
	for _, c := range []struct {
		lineInIdea, column int
		want               Caret
	}{
		{0, 3, Caret{1, 3}},
		{2, 99, Caret{3, 10}},
		{9, 0, Caret{3, 0}},
	} {
		if _, caret := list.Read(files[1], c.lineInIdea, c.column); caret != c.want {
			t.Errorf("line %d column %d: %v, want %v", c.lineInIdea, c.column, caret, c.want)
		}
	}
}

func TestTypingAddsAnIdeaAndAnEditRewritesOnlyItsOwnFile(t *testing.T) {
	stamp := fixClock(t)
	dir := t.TempDir()
	files := writeIdeas(t, dir, "# First idea\n\nWith its details\n", "Second idea\n")
	list, lines := openList(t, dir)
	times := backdate(t, files...)
	lines[len(lines)-1] = "- Third idea"
	save(t, list, lines)
	third := filepath.Join(dir, stamp+".md")
	if readFile(t, third) != "Third idea\n" {
		t.Error("the typed idea has no file")
	}
	assertUnchanged(t, times)
	lines[3] = "- Second idea edited"
	save(t, list, lines)
	if readFile(t, files[1]) != "Second idea edited\n" {
		t.Errorf("second: %q", readFile(t, files[1]))
	}
	delete(times, files[1])
	assertUnchanged(t, times)
	// Kept as written, heading and all, since its idea wasn't edited.
	if readFile(t, files[0]) != "# First idea\n\nWith its details\n" || len(IdeaFiles(dir)) != 3 {
		t.Error("the first idea's file was changed")
	}
}

func TestEmptyingAnIdeaMovesItsFileToDropped(t *testing.T) {
	dir := t.TempDir()
	files := writeIdeas(t, dir, "First idea\n", "Second idea\n")
	list, lines := openList(t, dir)
	lines[1] = "- "
	save(t, list, lines)
	if exists(files[1]) || readFile(t, filepath.Join(dir, DroppedDirectory, filepath.Base(files[1]))) != "Second idea\n" {
		t.Error("not moved to dropped/")
	}
	if readFile(t, files[0]) != "First idea\n" {
		t.Error("the first idea changed")
	}
	if list.FileAt(lines, 1) != "" {
		t.Error("an emptied bullet still has a file")
	}
}

func TestAnIdeaTypedAndErasedLeavesNoFile(t *testing.T) {
	dir := t.TempDir()
	files := writeIdeas(t, dir, "First idea\n")
	list, lines := openList(t, dir)
	lines[1] = "- x"
	save(t, list, lines)
	if len(IdeaFiles(dir)) != 2 {
		t.Fatal("the typed idea has no file")
	}
	lines[1] = "- "
	save(t, list, lines)
	if got := IdeaFiles(dir); !reflect.DeepEqual(got, files) || exists(filepath.Join(dir, DroppedDirectory)) {
		t.Errorf("left %q", got)
	}
}

func TestJoiningTwoIdeasKeepsTheFirstsFileAndDropsTheOther(t *testing.T) {
	dir := t.TempDir()
	files := writeIdeas(t, dir, "First\n", "Second\n", "Third\n")
	list, _ := openList(t, dir)
	save(t, list, []string{"- FirstSecond", "- Third", ""})
	if readFile(t, files[0]) != "FirstSecond\n" || exists(files[1]) || readFile(t, files[2]) != "Third\n" {
		t.Error("not joined into the first idea's file")
	}
	if readFile(t, filepath.Join(dir, DroppedDirectory, filepath.Base(files[1]))) != "Second\n" {
		t.Error("the joined idea was not kept in dropped/")
	}
}

func TestAnIdeaAnAgentAddsIsNeverOverwrittenAndShowsAtTheNextRead(t *testing.T) {
	dir := t.TempDir()
	files := writeIdeas(t, dir, "First idea\n", "Second idea\n")
	list, lines := openList(t, dir)
	if list.ChangedByOthers() {
		t.Fatal("changed right after reading")
	}
	agents := filepath.Join(dir, "2026-12-00-100000.md")
	writeFile(t, agents, "From the agent\n")
	lines[1] = "- Second idea edited"
	save(t, list, lines)
	if readFile(t, agents) != "From the agent\n" || readFile(t, files[1]) != "Second idea edited\n" {
		t.Error("the agent's idea was overwritten, or the edit lost")
	}
	if !list.ChangedByOthers() {
		t.Fatal("the agent's idea would never be read in")
	}
	// The caret on the edited idea, which the agent's, listed first, moves down a line.
	lines, caret := list.ReadIfChanged(lines, Caret{1, 4})
	if want := []string{"- From the agent", "- First idea", "- Second idea edited", ""}; !reflect.DeepEqual(lines, want) {
		t.Errorf("lines %q", lines)
	}
	if caret != (Caret{2, 4}) {
		t.Errorf("caret %v", caret)
	}
	if list.ChangedByOthers() {
		t.Error("still changed after reading")
	}
	if again, caret := list.ReadIfChanged(lines, Caret{3, 0}); !reflect.DeepEqual(again, lines) || caret != (Caret{3, 0}) {
		t.Error("read again without a change")
	}
}

func TestReadIfChangedMovesACaretOnABlankLineToTheEnd(t *testing.T) {
	dir := t.TempDir()
	writeIdeas(t, dir, "First idea\n")
	list, lines := openList(t, dir)
	writeFile(t, filepath.Join(dir, "2026-12-09-100000.md"), "From the agent\n")
	lines, caret := list.ReadIfChanged(lines, Caret{1, 0})
	if len(lines) != 3 || caret != (Caret{2, 0}) {
		t.Errorf("%q %v", lines, caret)
	}
}

func TestFileAtFindsTheIdeaALineBelongsTo(t *testing.T) {
	dir := t.TempDir()
	files := writeIdeas(t, dir, "First\n\ndetail\n", "Second\n")
	list, lines := openList(t, dir)
	for line, want := range map[int]string{0: files[0], 1: "", 2: files[0], 3: files[1], 4: ""} {
		if got := list.FileAt(lines, line); got != want {
			t.Errorf("line %d: %q, want %q", line, got, want)
		}
	}
	if IdeaIndexAt(lines, 3) != 1 || IdeaIndexAt(lines, 1) != -1 {
		t.Error("wrong idea index")
	}
}
