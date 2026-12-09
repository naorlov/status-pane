package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"pitwall/internal/later"
)

// ideasIn writes ideas into a new Later list, a day apart, and returns it and their files.
func ideasIn(t *testing.T, ideas ...string) (string, []string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "later")
	os.Mkdir(dir, 0o755)
	var files []string
	for n, idea := range ideas {
		file := filepath.Join(dir, fmt.Sprintf("2026-12-0%d-100000.md", n+1))
		os.WriteFile(file, []byte(idea), 0o644)
		files = append(files, file)
	}
	return dir, files
}

// shownRows are the editor's rows as drawn, each with its margin note after a |.
func shownRows(editor *MarkdownEditor) []string {
	var rows []string
	for _, row := range editor.Layout(40, "").Rows {
		// The caret's line is drawn from its runs, its bullet a - in the row's text.
		rows = append(rows, strings.Replace(strings.TrimRight(row.Text, " "), "•", "-", 1)+"|"+row.MarginNote)
	}
	return rows
}

func pressKeys(editor *MarkdownEditor, keys ...string) {
	for _, key := range keys {
		editor.Press(Key{Name: key}, 40, 3)
	}
}

func typeText(editor *MarkdownEditor, text string) {
	for _, r := range text {
		editor.Press(Key{Name: string(r), Text: string(r)}, 40, 3)
	}
}

func TestTheLaterTabOpensWithEveryIdeaThatHasDetailsFolded(t *testing.T) {
	dir, _ := ideasIn(t, "First\n\nIts detail\nAnother\n", "Second\n")
	editor := OpenIdeasEditor(dir, "")
	if got, want := shownRows(editor), []string{"  - First|▶3", "  - Second|", "|"}; !slices.Equal(got, want) {
		t.Fatalf("rows %q, want %q", got, want)
	}
	if editor.CaretLine != len(editor.Lines)-1 {
		t.Fatalf("the caret is on line %d, not the empty line after the ideas", editor.CaretLine)
	}
}

func TestShiftLeftFoldsAnIdeaFromAnyOfItsLinesAndShiftRightOpensIt(t *testing.T) {
	dir, files := ideasIn(t, "First\nIts detail\n", "Second\n")
	later.WriteUnfoldedIdeas(dir, map[string]bool{filepath.Base(files[0]): true})
	editor := OpenIdeasEditor(dir, files[0])
	if got, want := shownRows(editor), []string{"  - First|▼", "    Its detail|", "  - Second|", "|"}; !slices.Equal(got, want) {
		t.Fatalf("rows %q, want %q", got, want)
	}
	editor.CaretLine, editor.CaretColumn = 1, 4
	pressKeys(editor, "shift+left")
	if got, want := shownRows(editor), []string{"  - First|▶1", "  - Second|", "|"}; !slices.Equal(got, want) {
		t.Fatalf("folded, rows %q, want %q", got, want)
	}
	if editor.CaretLine != 0 {
		t.Fatalf("the caret is on line %d, not the idea's", editor.CaretLine)
	}
	if len(later.ReadUnfoldedIdeas(dir)) != 0 {
		t.Fatal("the folded idea is still named in the unfolded file")
	}
	pressKeys(editor, "shift+right")
	if got := shownRows(editor); !slices.Contains(got, "    Its detail|") {
		t.Fatalf("opened, rows %q", got)
	}
	if !later.ReadUnfoldedIdeas(dir)[filepath.Base(files[0])] {
		t.Fatal("the opened idea isn't named in the unfolded file")
	}
	pressKeys(editor, "down", "down", "shift+left")
	if got := shownRows(editor); !slices.Contains(got, "  - Second|") || editor.CaretLine != 2 {
		t.Fatalf("Shift+← on an idea without details changed something: %q, caret on %d", got, editor.CaretLine)
	}
}

func TestUpAndDownStepOverAFoldedIdeasDetails(t *testing.T) {
	dir, _ := ideasIn(t, "First\nOne\nTwo\n", "Second\n")
	editor := OpenIdeasEditor(dir, "")
	pressKeys(editor, "up")
	if editor.CaretLine != 3 {
		t.Fatalf("up from the end went to line %d, not the second idea's", editor.CaretLine)
	}
	pressKeys(editor, "up")
	if editor.CaretLine != 0 {
		t.Fatalf("up from the second idea went to line %d, not the first idea's", editor.CaretLine)
	}
	pressKeys(editor, "down")
	if editor.CaretLine != 3 {
		t.Fatalf("down from the folded idea went to line %d", editor.CaretLine)
	}
	pressKeys(editor, "left", "left", "left")
	if editor.CaretLine != 0 {
		t.Fatalf("left from the second idea's start went to line %d, into the folded details", editor.CaretLine)
	}
}

func TestEnterOnAFoldedIdeaStartsTheNextIdeaAfterItsDetails(t *testing.T) {
	dir, files := ideasIn(t, "First\nIts detail\n")
	editor := OpenIdeasEditor(dir, files[0])
	pressKeys(editor, "end", "enter")
	typeText(editor, "New")
	if want := []string{"- First", "  Its detail", "- New", ""}; !slices.Equal(editor.Lines, want) {
		t.Fatalf("lines %q, want %q", editor.Lines, want)
	}
	if text, _ := os.ReadFile(files[0]); string(text) != "First\nIts detail\n" {
		t.Fatalf("the folded idea's file became %q", text)
	}
	editor.CaretLine, editor.CaretColumn = 0, 4
	pressKeys(editor, "enter")
	if want := []string{"- Fi", "  Its detail", "- rst", "- New", ""}; !slices.Equal(editor.Lines, want) {
		t.Fatalf("split, lines %q, want %q", editor.Lines, want)
	}
}

func TestAnEditThatWouldChangeAFoldedDetailOpensItFirst(t *testing.T) {
	for _, edit := range []struct {
		name  string
		caret [2]int
		key   string
	}{
		{"Delete at the end of its line", [2]int{0, 7}, "delete"},
		{"Ctrl+K at the end of its line", [2]int{0, 7}, "ctrl+k"},
		{"Backspace at the start of the next idea", [2]int{2, 2}, "backspace"},
		{"Tab on the next idea", [2]int{2, 2}, "tab"},
	} {
		t.Run(edit.name, func(t *testing.T) {
			dir, files := ideasIn(t, "First\nIts detail\n", "Second\n")
			editor := OpenIdeasEditor(dir, "")
			editor.CaretLine, editor.CaretColumn = edit.caret[0], edit.caret[1]
			before := slices.Clone(editor.Lines)
			pressKeys(editor, edit.key)
			if !slices.Equal(editor.Lines, before) {
				t.Fatalf("the edit changed the folded idea: %q", editor.Lines)
			}
			if got := shownRows(editor); !slices.Contains(got, "    Its detail|") {
				t.Fatalf("the folded idea didn't open: %q", got)
			}
			if !later.ReadUnfoldedIdeas(dir)[filepath.Base(files[0])] {
				t.Fatal("the opened idea isn't named in the unfolded file")
			}
		})
	}
}

func TestEmptyingAFoldedIdeasLineDropsItWithItsDetails(t *testing.T) {
	dir, files := ideasIn(t, "First\nIts detail\n", "Second\n")
	editor := OpenIdeasEditor(dir, files[0])
	pressKeys(editor, "end", "ctrl+w")
	if want := []string{"- ", "- Second", ""}; !slices.Equal(editor.Lines, want) {
		t.Fatalf("lines %q, want %q", editor.Lines, want)
	}
	if _, err := os.Stat(files[0]); err == nil {
		t.Fatal("the emptied idea's file is still in the list")
	}
	if text, _ := os.ReadFile(filepath.Join(dir, later.DroppedDirectory, filepath.Base(files[0]))); string(text) != "First\nIts detail\n" {
		t.Fatalf("dropped/ holds %q, not the idea with its details", text)
	}
}

func TestCtrlOOpensEveryFoldedIdeaOrFoldsThemAll(t *testing.T) {
	dir, _ := ideasIn(t, "First\nOne\n", "Second\nTwo\n", "Third\n")
	editor := OpenIdeasEditor(dir, "")
	pressKeys(editor, "ctrl+o")
	if got, want := shownRows(editor), []string{"  - First|▼", "    One|", "  - Second|▼", "    Two|", "  - Third|", "|"}; !slices.Equal(got, want) {
		t.Fatalf("opened, rows %q, want %q", got, want)
	}
	editor.CaretLine, editor.CaretColumn = 3, 2
	pressKeys(editor, "shift+left", "ctrl+o")
	if got := shownRows(editor); !slices.Contains(got, "    One|") || !slices.Contains(got, "    Two|") {
		t.Fatalf("Ctrl+O with one idea folded didn't open them all: %q", got)
	}
	pressKeys(editor, "ctrl+o")
	if got, want := shownRows(editor), []string{"  - First|▶1", "  - Second|▶1", "  - Third|", "|"}; !slices.Equal(got, want) {
		t.Fatalf("folded, rows %q, want %q", got, want)
	}
}

func TestAnIdeaGivenItsFirstDetailWhileThePaneRunsStaysOpen(t *testing.T) {
	dir, files := ideasIn(t, "First\n", "Second\n")
	folds := newIdeaFolds(dir)
	editor := newIdeasEditor(dir, files[0], folds)
	pressKeys(editor, "end", "enter", "tab")
	typeText(editor, "A detail")
	if got := shownRows(editor); !slices.Contains(got, "    - A detail|") {
		t.Fatalf("a detail typed under an idea folded it: %q", got)
	}
	os.WriteFile(files[1], []byte("Second\nAdded by the agent\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "2026-12-09-100000.md"), []byte("Third\nWith a note\n"), 0o644)
	// Read again by an editor opened anew, as the tab does after another tab was shown.
	editor = newIdeasEditor(dir, "", folds)
	if got := shownRows(editor); !slices.Contains(got, "    Added by the agent|") || !slices.Contains(got, "    With a note|") {
		t.Fatalf("details another writer added came folded: %q", got)
	}
}
