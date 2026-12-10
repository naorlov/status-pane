package changes

import (
	"maps"
	"strings"
	"testing"
	"time"

	"pitwall/internal/plans"
)

func lineOf(t *testing.T, lines ChangeLines, heading, item string, occurrence int) ChangeLine {
	t.Helper()
	line, ok := lines.Get(LineKey{heading, item, occurrence})
	if !ok {
		var keys []LineKey
		for key := range lines.All() {
			keys = append(keys, key)
		}
		t.Fatalf("no line %q under %q among %+v", item, heading, keys)
	}
	return line
}

func TestUncommittedDiffDocumentHasAHeadingPerFileAndHunk(t *testing.T) {
	f := newFixture(t)
	repo, _, _ := sessionWithChanges(t, f, "Add the parser")
	session := NewSession("test", false, f.dirs)
	session.Read(f.statusFile, time.Now())
	document := DiffDocument(repo.root, "", session.ShownPath)
	for _, part := range []string{
		"# repo: uncommitted\n\n\n## parser.py\n\n### parser.py:1\n```\n one\n two\n+three\n```\n",
		"\n## scratch.txt\n\n### scratch.txt:1\n```\n+not the session's\n```\n",
		"\n## tests/notes.md\n\n### tests/notes.md:1\n```\n+notes\n```\n",
	} {
		if !strings.Contains(document.Text, part) {
			t.Errorf("document lacks %q:\n%s", part, document.Text)
		}
	}
	title := "# repo: uncommitted"
	if line := lineOf(t, document.Lines, title, title, 0); line.Reference != "@uncommitted ~/repo" || line.CanOpen {
		t.Errorf("title's line = %+v", line)
	}
	if line := lineOf(t, document.Lines, "### parser.py:1", "+three", 0); line.Reference != `@file parser.py:3 ("three")` || line.Root != repo.root {
		t.Errorf("+three's line = %+v", line)
	}
	if line := lineOf(t, document.Lines, "## tests/notes.md", "## tests/notes.md", 0); line.Reference != "@file tests/notes.md" {
		t.Errorf("notes.md's heading = %+v", line)
	}
}

func TestCommitDiffDocumentListsMessageAndFilesBeforeHunks(t *testing.T) {
	f := newFixture(t)
	repo, _, _ := sessionWithChanges(t, f, "Add the parser")
	repo.git("commit", "-q", "--amend", "-m", "Add the parser", "-m", "Why it reads lines.\n\n  Indented.  ")
	commit := strings.TrimSpace(repo.git("rev-parse", "--short", "HEAD"))
	session := NewSession("test", false, f.dirs)
	session.Read(f.statusFile, time.Now())
	document := DiffDocument(repo.root, commit, session.ShownPath)
	title := "# " + commit + " Add the parser"
	want := title + "\n\nWhy it reads lines.\n\n  Indented.\n\n- parser.py ·" + Glue + "+1" + Glue + "−0\n\n## parser.py\n\n### parser.py:1\n```\n one\n+two\n```\n"
	if document.Text != want {
		t.Errorf("document =\n%q\nwant\n%q", document.Text, want)
	}
	reference := "@commit " + commit
	for _, item := range []string{title, "Why it reads lines.", "Indented."} {
		if line := lineOf(t, document.Lines, title, item, 0); line.Reference != reference {
			t.Errorf("%q's line = %+v", item, line)
		}
	}
	if line := lineOf(t, document.Lines, title, "- parser.py ·"+Glue+"+1"+Glue+"−0", 0); line.Reference != reference+" parser.py" {
		t.Errorf("the file's line = %+v", line)
	}
	if line := lineOf(t, document.Lines, "### parser.py:1", "+two", 0); line.Reference != reference+` parser.py:2 ("two")` {
		t.Errorf("+two's line = %+v", line)
	}
}

func TestAFileDiffDocumentNamesTheLineACommentIsOn(t *testing.T) {
	file := &ScopedFile{Root: "/r", Path: "doc.md"}
	diff := "diff --git a/doc.md b/doc.md\n--- a/doc.md\n+++ b/doc.md\n@@ -4,6 +4,6 @@ Title\n intro\n ```\n-old \"quoted\" line\n+new line\n ```\n \n+```\n"
	shown := func(path string) string { return strings.TrimPrefix(path, "/r/") }
	document := FileDiffDocument(file, diff, shown, 0, "")
	want := "# doc.md\n\n### doc.md:4 Title\n```\n intro\n\u200b ```\n-old \"quoted\" line\n+new line\n\u200b ```\n \n+```\n```\n"
	if document.Text != want {
		t.Errorf("document =\n%q\nwant\n%q", document.Text, want)
	}
	for item, reference := range map[string]string{
		"### doc.md:4 Title": "@file doc.md:4",
		"intro":              `@file doc.md:4 ("intro")`,
		"\u200b ```":         "@file doc.md:5 (\"```\")",
		`-old "quoted" line`: `@file doc.md:6 (old) ("old 'quoted' line")`,
		"+new line":          `@file doc.md:6 ("new line")`,
		"+```":               "@file doc.md:9 (\"```\")",
	} {
		if line := lineOf(t, document.Lines, "### doc.md:4 Title", item, 0); line.Reference != reference {
			t.Errorf("%q's reference = %q, want %q", item, line.Reference, reference)
		}
	}
	if line := lineOf(t, document.Lines, "### doc.md:4 Title", "\u200b ```", 1); line.Reference != "@file doc.md:7 (\"```\")" {
		t.Errorf("the second fence's reference = %q", line.Reference)
	}
	if document.Lines.Len() != 8 {
		t.Errorf("%d lines; the blank context line takes no comment", document.Lines.Len())
	}

	empty := FileDiffDocument(file, "", shown, 0, "")
	if empty.Text != "# doc.md\n\nNo changes to show." {
		t.Errorf("empty = %q", empty.Text)
	}
	file.Reviewed = true
	if empty := FileDiffDocument(file, "", shown, 12, ""); empty.Text != "# doc.md\n\nNo changes since your review." {
		t.Errorf("empty and reviewed = %q", empty.Text)
	}
}

func TestASideBySideDiffPairsEachRunOfRemovedLinesWithTheAddedOnesAfterIt(t *testing.T) {
	rows := SideBySideRows([]string{"-a", "-b", "+c", " d", "+e", "-f", "+ggggggggggggggggggg"}, 5, 7, 6)
	want := []SideBySideRow{
		{SideBySideMark + "-a     │ +c", "7", "c"},
		{SideBySideMark + "-b     │ ", "6 (old)", "b"},
		{SideBySideMark + " d     │  d", "8", "d"},
		{SideBySideMark + "       │ +e", "9", "e"},
		{SideBySideMark + "-f     │ +ggggg", "10", "ggggggggggggggggggg"},
	}
	if len(rows) != len(want) {
		t.Fatalf("rows = %q", rows)
	}
	for i := range want {
		if rows[i] != want[i] {
			t.Errorf("row %d = %q, want %q", i, rows[i], want[i])
		}
	}

	file := &ScopedFile{Root: "/r", Path: "a.py"}
	document := FileDiffDocument(file, "@@ -5,2 +5,2 @@ def f():\n-x\n+y\n z\n", func(path string) string { return "a.py" }, 4, "")
	want2 := "# a.py\n\n### a.py:5 def f():\n```\n" + SideBySideMark + "-x   │ +y\n" + SideBySideMark + " z   │  z\n```\n"
	if document.Text != want2 {
		t.Errorf("document = %q", document.Text)
	}
	if line := lineOf(t, document.Lines, "### a.py:5 def f():", "-x   │ +y", 0); line.Reference != `@file a.py:5 ("y")` {
		t.Errorf("reference = %q", line.Reference)
	}
}

func TestTheSelectedLineIsFoundByItsHeadingTextAndHowManyLikeItComeFirst(t *testing.T) {
	var lines ChangeLines
	lines.Add("# t", "# t", ChangeLine{Reference: "@file t"})
	lines.Add("### t:1", "### t:1", ChangeLine{Reference: "@file t:1"})
	lines.Add("### t:1", "+x", ChangeLine{Reference: "@file t:1 (\"x\")"})
	lines.Add("### t:1", "+x", ChangeLine{Reference: "@file t:2 (\"x\")"})
	items := []string{"# t", "### t:1", "+x", "", "+x"}
	headingOf := []int{0, 1, 1, 1, 1}
	if line, ok := SelectedChangeLine(lines, items, headingOf, 4); !ok || line.Reference != `@file t:2 ("x")` {
		t.Errorf("selected = %+v, %v", line, ok)
	}
	if _, ok := SelectedChangeLine(lines, items, headingOf, 3); ok {
		t.Error("a blank line has a reference")
	}
	if _, ok := SelectedChangeLine(lines, []string{"loose"}, []int{-1}, 0); ok {
		t.Error("a line under no heading found")
	}
	byReference := lines.ItemsByReference()
	if byReference[`@file t:2 ("x")`] != "+x" || len(byReference) != 4 {
		t.Errorf("items by reference = %v", byReference)
	}
	if reference, ok := ChangeReferenceOf(`@file t:2 ("x") why?`, maps.Keys(byReference)); !ok || reference != `@file t:2 ("x")` {
		t.Errorf("reference = %q", reference)
	}
	if reference, ok := ChangeReferenceOf("@file t", maps.Keys(byReference)); !ok || reference != "@file t" {
		t.Errorf("reference = %q", reference)
	}
	if _, ok := ChangeReferenceOf("@file tx why", maps.Keys(byReference)); ok {
		t.Error("a reference that is only a prefix of a word matched")
	}
	if !ChangeReferencePattern.MatchString("@commit abc why") || ChangeReferencePattern.MatchString("why @file x") {
		t.Error("ChangeReferencePattern")
	}
}

func TestReviewCommentsAreGroupedByWhatTheyAreOn(t *testing.T) {
	places := GroupReviewComments([]string{
		`@file parser.py:3 ("three") why three?`,
		"a request about the status",
		`@commit abc123 parser.py:2 ("two") why two?`,
		"@commit abc123 parser.py why this file?",
		"@file parser.py and this?",
		"@uncommitted ~/repo all of it",
	})
	want := []ReviewTarget{
		{"parser.py", []ReviewComment{{0, `:3 ("three") why three?`}, {4, "and this?"}}},
		{"commit abc123 parser.py", []ReviewComment{{2, `:2 ("two") why two?`}}},
		{"commit abc123", []ReviewComment{{3, "parser.py why this file?"}}},
		{"uncommitted ~/repo", []ReviewComment{{5, "all of it"}}},
	}
	if len(places) != len(want) {
		t.Fatalf("places = %+v", places)
	}
	for i := range want {
		if places[i].Place != want[i].Place || len(places[i].Comments) != len(want[i].Comments) {
			t.Errorf("place %d = %+v, want %+v", i, places[i], want[i])
			continue
		}
		for j := range want[i].Comments {
			if places[i].Comments[j] != want[i].Comments[j] {
				t.Errorf("place %d comment %d = %+v, want %+v", i, j, places[i].Comments[j], want[i].Comments[j])
			}
		}
	}
}

func TestADiffKeepsATopLevelDirectoryNamedAOrB(t *testing.T) {
	repo := newRepo(t, tempDir(t), "main")
	repo.write("a/x.py", "one\n")
	repo.write("b/y.py", "one\n")
	repo.commit("Start")
	repo.write("a/x.py", "two\n")
	repo.write("b/y.py", "two\n")
	document := DiffDocument(repo.root, "", func(path string) string { return path })
	for _, heading := range []string{"\n## a/x.py\n", "\n## b/y.py\n"} {
		if !strings.Contains(document.Text, heading) {
			t.Errorf("document lacks %q:\n%s", heading, document.Text)
		}
	}
}

func TestALineStartingLikeADiffHeaderIsPartOfItsHunk(t *testing.T) {
	repo := newRepo(t, tempDir(t), "main")
	repo.write("query.sql", "-- old comment\nselect 1;\n")
	repo.commit("Start")
	repo.write("query.sql", "++ new line\nselect 1;\n")
	document := DiffDocument(repo.root, "", func(path string) string { return path })
	want := "\n## query.sql\n\n### query.sql:1\n```\n--- old comment\n+++ new line\n select 1;\n```\n"
	if !strings.Contains(document.Text, want) {
		t.Errorf("document lacks %q:\n%s", want, document.Text)
	}
}

func TestAFenceOnAContextLineStaysInsideTheSideBySideCodeBlock(t *testing.T) {
	file := &ScopedFile{Root: "/r", Path: "doc.md"}
	diff := "@@ -1,4 +1,4 @@\n intro\n ```\n-old\n+new\n ```\n"
	document := FileDiffDocument(file, diff, func(string) string { return "doc.md" }, 8, "")
	var code []string
	for _, line := range plans.Lines(document.Text, false) {
		if line.InCode {
			code = append(code, line.Text)
		}
	}
	if len(code) != 4 {
		t.Fatalf("code lines = %q in\n%s", code, document.Text)
	}
	if line := lineOf(t, document.Lines, "### doc.md:1", strip(code[3]), 1); line.Reference != "@file doc.md:4 (\"```\")" {
		t.Errorf("the last fence's reference = %q", line.Reference)
	}
}

func TestRangeReferenceNamesFirstToLastLineOfOneFile(t *testing.T) {
	first := `@file a.py:3 (old) ("x = 1")`
	got, ok := RangeReference(first, `@file a.py:5 ("y = 2")`)
	if want := `@file a.py:3 (old)-5 ("x = 1")`; !ok || got != want {
		t.Fatalf("got %q, %v; want %q", got, ok, want)
	}
	if _, ok := RangeReference(first, `@file b.py:5 ("y = 2")`); ok {
		t.Fatal("named lines of two files as one range")
	}
	got, ok = RangeReference(`@file a.py:3 (main..feature) ("x = 1")`, `@file a.py:5 (old) (main..feature) ("y = 2")`)
	if want := `@file a.py:3-5 (old) (main..feature) ("x = 1")`; !ok || got != want {
		t.Fatalf("got %q, %v; want %q", got, ok, want)
	}
}

func TestCutRangeToFirstLineKeepsOnlyTheFirstLine(t *testing.T) {
	if got, want := CutRangeToFirstLine(`@file a.py:3 (old)-5 ("x = 1") why?`), `@file a.py:3 (old) ("x = 1") why?`; got != want {
		t.Fatalf("cut to %q, want %q", got, want)
	}
	if got, want := CutRangeToFirstLine(`@file a.py:3-5 (main..feature) ("x = 1") why?`), `@file a.py:3 (main..feature) ("x = 1") why?`; got != want {
		t.Fatalf("cut to %q, want %q", got, want)
	}
}

func TestLineReferencesNameTheBranchRangeAfterTheLineNumber(t *testing.T) {
	file := &ScopedFile{Root: "/r", Path: "a.py"}
	document := FileDiffDocument(file, "@@ -5,2 +5,2 @@ def f():\n-x\n+y\n z\n", func(string) string { return "a.py" }, 0, "main..feature")
	for item, reference := range map[string]string{
		"### a.py:5 def f():": "@file a.py:5 (main..feature)",
		"-x":                  `@file a.py:5 (old) (main..feature) ("x")`,
		"+y":                  `@file a.py:5 (main..feature) ("y")`,
	} {
		if line := lineOf(t, document.Lines, "### a.py:5 def f():", item, 0); line.Reference != reference {
			t.Errorf("%q's reference = %q, want %q", item, line.Reference, reference)
		}
	}
	if line := lineOf(t, document.Lines, "# a.py", "# a.py", 0); line.Reference != "@file a.py" {
		t.Errorf("the title's reference = %q", line.Reference)
	}
}
