package ui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"pitwall/internal/later"
	"pitwall/internal/plans"
)

// The cases are the Python viewer's DraftEditor after random keys on a few seed drafts, at random widths.
func TestDraftEditorEditsAndLaysOutAsThePythonViewerDid(t *testing.T) {
	data, err := os.ReadFile("testdata/draft_editor.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Seed    string
		Width   int
		Presses [][2]string
		Focus   bool
		Prefix  string
		Lines   []string
		Caret   [2]int
		Saved   *string
		Rows    []struct {
			Text  string
			Attr  caseAttr
			Links [][3]json.RawMessage
		}
		Runs        map[string][][3]json.RawMessage
		LineOfRow   []int `json:"line_of_row"`
		CaretRow    int   `json:"caret_row"`
		CaretColumn int   `json:"caret_column"`
	}
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	for n, c := range cases {
		file := filepath.Join(t.TempDir(), "s.plan.draft."+strconv.Itoa(n))
		if c.Seed != "" {
			os.WriteFile(file, []byte(c.Seed+"\n"), 0o644)
		}
		editor := OpenDraftEditor(file)
		for _, press := range c.Presses {
			if press[0] != "" {
				editor.Press(Key{Name: press[0]}, c.Width, 3)
				continue
			}
			for _, r := range press[1] {
				editor.Press(Key{Name: string(r), Text: string(r)}, c.Width, 3)
			}
		}
		editor.HasFocus = c.Focus
		if !slices.Equal(editor.Lines, c.Lines) || editor.CaretLine != c.Caret[0] || editor.CaretColumn != c.Caret[1] {
			t.Errorf("case %d: %q caret %d,%d, want %q caret %v\nkeys %q", n, editor.Lines, editor.CaretLine, editor.CaretColumn, c.Lines, c.Caret, c.Presses)
			continue
		}
		saved, err := os.ReadFile(file)
		if (err == nil) != (c.Saved != nil) || c.Saved != nil && string(saved) != *c.Saved {
			t.Errorf("case %d: saved %q, want %v", n, saved, c.Saved)
		}
		layout := editor.Layout(c.Width, c.Prefix)
		if len(layout.Rows) != len(c.Rows) || !slices.Equal(layout.LineOfRow, c.LineOfRow) || layout.CaretRow != c.CaretRow || layout.CaretColumn != c.CaretColumn {
			t.Errorf("case %d: %d rows %v caret %d,%d, want %d %v %d,%d\n%q", n, len(layout.Rows), layout.LineOfRow, layout.CaretRow, layout.CaretColumn, len(c.Rows), c.LineOfRow, c.CaretRow, c.CaretColumn, c.Lines)
			continue
		}
		for i, want := range c.Rows {
			row := layout.Rows[i]
			var links []Link
			for _, link := range want.Links {
				var l Link
				json.Unmarshal(link[0], &l.Start)
				json.Unmarshal(link[1], &l.End)
				json.Unmarshal(link[2], &l.URL)
				links = append(links, l)
			}
			if row.Text != want.Text || row.Attr != want.Attr.attr() || !slices.Equal(row.Links, links) {
				t.Errorf("case %d row %d: %q %v %v, want %q %v %v", n, i, row.Text, row.Attr, row.Links, want.Text, want.Attr.attr(), links)
			}
		}
		for rowText, wantRuns := range c.Runs {
			row, _ := strconv.Atoi(rowText)
			var runs []StyledRun
			for _, run := range wantRuns {
				var r StyledRun
				var a caseAttr
				json.Unmarshal(run[0], &r.Column)
				json.Unmarshal(run[1], &r.Text)
				json.Unmarshal(run[2], &a)
				r.Attr = a.attr()
				runs = append(runs, r)
			}
			if !slices.Equal(layout.CaretLineRuns[row], runs) {
				t.Errorf("case %d row %d runs: %v, want %v", n, row, layout.CaretLineRuns[row], runs)
			}
		}
	}
}

func fileContents(t *testing.T, dir string) []string {
	entries, _ := os.ReadDir(dir)
	var found []string
	for _, entry := range entries {
		// The list's unfolded file names ideas; it is none.
		if entry.Type().IsRegular() && entry.Name() != "unfolded" {
			text, err := os.ReadFile(filepath.Join(dir, entry.Name()))
			if err != nil {
				t.Fatal(err)
			}
			found = append(found, string(text))
		}
	}
	slices.Sort(found)
	return found
}

// The cases are the Python viewer's IdeasEditor after random keys on a few seed lists of ideas:
// its lines, caret and layout, and what its files and dropped/ hold.
func TestIdeasEditorEditsTheIdeasAsThePythonViewerDid(t *testing.T) {
	data, err := os.ReadFile("testdata/ideas_editor.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Seed      []string
		Width     int
		Presses   [][2]string
		Lines     []string
		Caret     [2]int
		Files     []string
		Dropped   []string
		CaretIdea *string `json:"caret_idea"`
		Rows      []string
		Runs      map[string][][3]json.RawMessage
	}
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	for n, c := range cases {
		dir := filepath.Join(t.TempDir(), "later")
		os.Mkdir(dir, 0o755)
		open := map[string]bool{}
		for i, text := range c.Seed {
			name := "2026-12-0" + strconv.Itoa(i+1) + "-120000.md"
			os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644)
			open[name] = true
		}
		// Recorded before ideas folded, so every idea starts open.
		later.WriteUnfoldedIdeas(dir, open)
		editor := OpenIdeasEditor(dir, "")
		for _, press := range c.Presses {
			if press[0] != "" {
				editor.Press(Key{Name: press[0]}, c.Width, 3)
				continue
			}
			for _, r := range press[1] {
				editor.Press(Key{Name: string(r), Text: string(r)}, c.Width, 3)
			}
		}
		if !slices.Equal(editor.Lines, c.Lines) || editor.CaretLine != c.Caret[0] || editor.CaretColumn != c.Caret[1] {
			t.Errorf("case %d: %q caret %d,%d, want %q caret %v\nkeys %q", n, editor.Lines, editor.CaretLine, editor.CaretColumn, c.Lines, c.Caret, c.Presses)
			continue
		}
		if files, dropped := fileContents(t, dir), fileContents(t, filepath.Join(dir, "dropped")); !slices.Equal(files, c.Files) || !slices.Equal(dropped, c.Dropped) {
			t.Errorf("case %d: files %q dropped %q, want %q %q", n, files, dropped, c.Files, c.Dropped)
		}
		caretIdea := ""
		if file := editor.CaretIdeaFile(); file != "" {
			text, _ := os.ReadFile(file)
			caretIdea = string(text)
		}
		if c.CaretIdea != nil && caretIdea != *c.CaretIdea || c.CaretIdea == nil && caretIdea != "" {
			t.Errorf("case %d: the caret's idea %q, want %v", n, caretIdea, c.CaretIdea)
		}
		layout := editor.Layout(c.Width, "")
		var rows []string
		for _, row := range layout.Rows {
			rows = append(rows, row.Text)
		}
		if !slices.Equal(rows, c.Rows) {
			t.Errorf("case %d: rows %q, want %q", n, rows, c.Rows)
		}
		for rowText, wantRuns := range c.Runs {
			row, _ := strconv.Atoi(rowText)
			var runs []StyledRun
			for _, run := range wantRuns {
				var r StyledRun
				var a caseAttr
				json.Unmarshal(run[0], &r.Column)
				json.Unmarshal(run[1], &r.Text)
				json.Unmarshal(run[2], &a)
				r.Attr = a.attr()
				runs = append(runs, r)
			}
			if !slices.Equal(layout.CaretLineRuns[row], runs) {
				t.Errorf("case %d row %d runs: %v, want %v", n, row, layout.CaretLineRuns[row], runs)
			}
		}
	}
}

func TestAWrappedDetailKeepsItsIndentWhenTheCaretMovesOntoIt(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "later")
	os.Mkdir(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "2026-12-01-120000.md"), []byte("An idea\n\nIts detail, long enough to wrap over two rows of the pane\n"), 0o644)
	editor := OpenIdeasEditor(dir, "")
	detail := slices.IndexFunc(editor.Lines, func(line string) bool { return strings.Contains(line, "detail") })
	detailRowsWithCaretOn := func(line int) []string {
		editor.CaretLine, editor.CaretColumn = line, 0
		layout := editor.Layout(30, "")
		var rows []string
		for i, row := range layout.Rows {
			if layout.LineOfRow[i] == detail {
				rows = append(rows, strings.TrimRight(row.Text, " "))
			}
		}
		return rows
	}
	if on, off := detailRowsWithCaretOn(detail), detailRowsWithCaretOn(0); !slices.Equal(on, off) {
		t.Errorf("with the caret on the detail:\n%q\nwith it elsewhere:\n%q", on, off)
	}
}

// A line's rows after the first start at one column whether the caret is on the line or not, so
// the line keeps its shape when the caret comes to it, but for a task's checkbox, four columns of
// source that are drawn as one mark. The lines are those of the recorded cases.
func TestEveryEditorLineWrapsAtTheSameColumnWithTheCaretOnItAndOff(t *testing.T) {
	var cases []struct {
		Width int
		Lines []string
	}
	for _, file := range []string{"testdata/draft_editor.json", "testdata/ideas_editor.json"} {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		var more []struct {
			Width int
			Lines []string
		}
		if err := json.Unmarshal(data, &more); err != nil {
			t.Fatal(err)
		}
		cases = append(cases, more...)
	}
	continuationColumns := func(layout EditorLayout, line int) []int {
		var columns []int
		first := true
		for row, of := range layout.LineOfRow {
			if of != line {
				continue
			}
			if !first {
				// Under the caret a row can start with a space of the source, so its runs say where it starts.
				column := leadingSpaces(layout.Rows[row].Text)
				if runs := layout.CaretLineRuns[row]; len(runs) > 0 {
					column = runs[0].Column
				}
				columns = append(columns, column)
			}
			first = false
		}
		return columns
	}
	for n, c := range cases {
		for _, width := range []int{c.Width, 10, 14, 20} {
			editor := &MarkdownEditor{Lines: c.Lines, GoalColumn: -1}
			for index, source := range c.Lines {
				if editor.inCode(index) || plans.FencePattern.MatchString(source) {
					continue
				}
				editor.HasFocus = false
				off := continuationColumns(editor.Layout(width, ""), index)
				editor.HasFocus, editor.CaretLine, editor.CaretColumn = true, index, 0
				on := continuationColumns(editor.Layout(width, ""), index)
				if len(off) == 0 || len(on) == 0 {
					continue
				}
				want := off[0]
				if item := plans.ListItemStartPattern.FindStringSubmatch(source); item != nil && item[5] != "" {
					want += len(item[5])
				}
				if on[0] != want {
					t.Errorf("case %d width %d line %q: wraps at column %d, %d under the caret", n, width, source, off[0], on[0])
				}
			}
		}
	}
}
