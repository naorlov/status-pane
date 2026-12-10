package changes

import (
	"reflect"
	"strings"
	"testing"
)

func sampleFiles() []*ScopedFile {
	file := func(path, added, removed string, reviewed, everReviewed bool) *ScopedFile {
		return &ScopedFile{Root: "/w/repo", Path: path, Added: added, Removed: removed, Base: "HEAD", Reviewed: reviewed, EverReviewed: everReviewed}
	}
	return []*ScopedFile{
		file("a/b/c.py", "1", "2", false, false),
		file("a/b/d.py", "new", "", true, true),
		file("a/e.py", "-", "-", false, true),
		file("f.py", "3", "0", true, true),
		file("tests/notes.md", "new", "", false, false),
		file("x/y/a_very_long_file_name_indeed.py", "10", "200", false, false),
	}
}

func TestDirectoryTreeSharesARowWithAnOnlySubdirectory(t *testing.T) {
	files := sampleFiles()
	type row struct {
		depth      int
		name, path string
	}
	var got []row
	for _, r := range DirectoryTree(files) {
		path := r.Directory
		if r.File != nil {
			path = r.File.Path
		}
		got = append(got, row{r.Depth, r.Name, path})
	}
	want := []row{
		{0, "a/", "a/"}, {1, "b/", "a/b/"}, {2, "c.py", "a/b/c.py"}, {2, "d.py", "a/b/d.py"}, {1, "e.py", "a/e.py"},
		{0, "f.py", "f.py"}, {0, "tests/", "tests/"}, {1, "notes.md", "tests/notes.md"},
		{0, "x/y/", "x/y/"}, {1, "a_very_long_file_name_indeed.py", "x/y/a_very_long_file_name_indeed.py"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("tree = %v", got)
	}
}

func TestTheFileListHasAHeadingPerRepoWhenThereAreSeveral(t *testing.T) {
	files := append(sampleFiles(), &ScopedFile{Root: "/w/other", Path: "z.py", Added: "1", Removed: "0"})
	var texts []string
	for _, row := range FileListRows(files, nil, 24) {
		texts = append(texts, strings.ReplaceAll(row.Text, Glue, "_"))
	}
	want := []string{
		" repo", "   a/", "     b/", "       c.py ·_+1_−2", " ✓     d.py · reviewed", " ●   e.py ·_binary", " ✓ f.py · reviewed",
		"   tests/", "     notes.md ·_new", "   x/y/", "     …deed.py ·_+10_−200", " other", "   z.py ·_+1_−0",
	}
	if !reflect.DeepEqual(texts, want) {
		t.Errorf("rows =\n%q\nwant\n%q", texts, want)
	}
	if rows := FileListRows(files[:6], nil, 12); rows[0].Text != "   a/" || rows[2].Text != "       …y ·"+Glue {
		t.Errorf("12 wide = %q, %q", rows[0].Text, rows[2].Text)
	}
	entries := FileListEntries(files, nil)
	if !entries[0].IsHeading() || entries[0].Name != "repo" || entries[11].Root != "/w/other" {
		t.Errorf("entries = %+v", entries)
	}
	if key, ok := entries[0].Key(); !ok || key != (FileKey{"/w/repo", ""}) {
		t.Errorf("the heading's key = %v", key)
	}
	if key, ok := entries[2].Key(); !ok || key != (FileKey{"/w/repo", "a/b/"}) {
		t.Errorf("b/'s key = %v", key)
	}
	if key, ok := entries[3].Key(); !ok || key != (FileKey{"/w/repo", "a/b/c.py"}) {
		t.Errorf("c.py's key = %v", key)
	}
	if under := FilesUnder(files, FileKey{"/w/repo", "a/"}); len(under) != 3 || under[2].Path != "a/e.py" {
		t.Errorf("files under a/ = %v", under)
	}
	if rows := FileListRows(nil, nil, 24); len(rows) != 1 || rows[0].Text != " No files" || rows[0].Kind != FileListRowNoFiles {
		t.Errorf("no files = %+v", rows)
	}
	allReviewed := FileListRows([]*ScopedFile{{Root: "/r", Path: "d/x", Reviewed: true}}, nil, 24)
	if allReviewed[0].Text != " ✓ d/" || allReviewed[0].Kind != FileListRowDirectory || allReviewed[1].Kind != FileListRowReviewedFile {
		t.Errorf("a reviewed directory = %+v", allReviewed)
	}
}

func TestAFoldedDirectoryOrRepoHidesItsFilesAndCountsThem(t *testing.T) {
	files := append(sampleFiles(), &ScopedFile{Root: "/w/other", Path: "z.py", Added: "1", Removed: "0"})
	folded := map[FileKey]bool{{"/w/repo", "a/"}: true, {"/w/repo", "x/y/"}: true, {"/w/other", ""}: true}
	var texts []string
	for _, row := range FileListRows(files, folded, 30) {
		texts = append(texts, strings.ReplaceAll(row.Text, Glue, "_"))
	}
	want := []string{" repo", "   a/ ▸ 3 files", " ✓ f.py · reviewed", "   tests/", "     notes.md ·_new", "   x/y/ ▸ 1 file", " other ▸ 1 file"}
	if !reflect.DeepEqual(texts, want) {
		t.Errorf("rows =\n%q\nwant\n%q", texts, want)
	}
	// A lone repo has no heading, so its fold would hide every file with no row to open it from.
	if rows := FileListRows(files[:1], map[FileKey]bool{{"/w/repo", ""}: true}, 30); len(rows) != 2 {
		t.Errorf("a lone repo folded = %+v", rows)
	}
}

func TestFilesInScope(t *testing.T) {
	b, a := &ScopedFile{Path: "b"}, &ScopedFile{Path: "a"}
	repos := []RepoChanges{{Root: "/r", Uncommitted: []ChangedFile{{"z", "1", "0"}, {"y", "new", ""}}, FilesSinceReview: []*ScopedFile{b, a}, BranchFiles: []*ScopedFile{b}}}
	if files := FilesInScope(repos, ScopeSinceReview); len(files) != 2 || files[0] != a || files[1] != b || repos[0].FilesSinceReview[0] != b {
		t.Errorf("since review = %v", files)
	}
	if files := FilesInScope(repos, ScopeUncommitted); len(files) != 2 || *files[0] != (ScopedFile{Root: "/r", Path: "y", Added: "new", Base: "HEAD"}) {
		t.Errorf("uncommitted = %+v", files)
	}
	if files := FilesInScope(repos, ScopeCommits); files != nil {
		t.Errorf("commits = %v", files)
	}
}

func TestTheHeaderLineSaysWhatIsShownAndHowToLeave(t *testing.T) {
	files := sampleFiles()
	for _, test := range []struct {
		scope    Scope
		comments int
		opened   *OpenedChange
		title    string
		want     string
	}{
		{ScopeSinceReview, 0, nil, "", "Since review · 6 files ·_+14_−202 · Esc back to the status"},
		{ScopeCommits, 1, nil, "", "Commits in 2 repos · Enter opens one · 1 open comment · Esc back to the status"},
		{ScopeBranch, 3, nil, "Since main", "Since main · 6 files ·_+14_−202 · 3 open comments · Esc back to the status"},
		{ScopeUncommitted, 0, &OpenedChange{"/w/repo", ""}, "", "Uncommitted in repo · Esc back to the list"},
		{ScopeCommits, 2, &OpenedChange{"/w/repo", "abc"}, "", "Commit abc · 2 open comments · Esc back to the list"},
	} {
		if got := strings.ReplaceAll(HeaderLine(test.scope, files, 2, test.comments, test.opened, test.title), Glue, "_"); got != test.want {
			t.Errorf("got %q, want %q", got, test.want)
		}
	}
	if got := HeaderLine(ScopeUncommitted, files[:1], 1, 0, nil, ""); !strings.HasPrefix(got, "Uncommitted · 1 file ·") {
		t.Errorf("one file = %q", got)
	}
}

func TestEmptyScopeTextAndBranchScopeTitle(t *testing.T) {
	bases := map[string]BranchRange{"/w/repo": {BaseRef: "main", BaseCommit: "x"}, "/w/a-b": {MissingRevision: "master"}, "/w/a/b": {MissingRevision: "main"}, "/w/c": {BaseRef: "dev", BaseCommit: "y"}}
	if got := BranchScopeTitle(bases); got != "Since dev, main · No main in b · No master in a-b" {
		t.Errorf("title = %q", got)
	}
	for scope, want := range map[Scope]string{
		ScopeSinceReview: "Nothing changed since the session started.",
		ScopeUncommitted: "Nothing uncommitted.",
		ScopeBranch:      "Nothing differs from dev, main.",
	} {
		if got := EmptyScopeText(scope, false, bases); got != want {
			t.Errorf("%s: %q", scope, got)
		}
	}
	if got := EmptyScopeText(ScopeSinceReview, true, nil); got != "Everything is reviewed." {
		t.Errorf("all reviewed: %q", got)
	}
	if got := EmptyScopeText(ScopeBranch, false, map[string]BranchRange{"/w/a": {MissingRevision: "main"}}); got != "No repo has a base to compare with; /base names one." {
		t.Errorf("no base: %q", got)
	}
	if NoChangesText("Kimi") != "No changes in this session yet: none in its working directory's repo or a repo Kimi edited a file in." {
		t.Error(NoChangesText("Kimi"))
	}
	if ScopeBranch.Title() != "Branch" || Scopes[0] != ScopeSinceReview || string(ScopeSinceReview) != "since_review" {
		t.Error("scopes")
	}
}

func TestTheFileListShowsBesideTheDiffOnAWidePane(t *testing.T) {
	yes, no := true, false
	for _, test := range []struct {
		setting string
		width   int
		split   *bool
		want    int
	}{
		{"", 119, nil, 0}, {"", 120, nil, 40}, {"", 200, nil, 66},
		{"", 49, &yes, 0}, {"", 50, &yes, 24}, {"", 200, &no, 0},
		{"wide", 60, nil, 24}, {"narrow", 200, nil, 0}, {"80", 79, nil, 0}, {"80", 80, nil, 26}, {"8x", 119, nil, 0},
		{"99999999999999999999999", 200, nil, 0},
	} {
		t.Setenv("PITWALL_DIFF", test.setting)
		if got := ChangesListWidth(test.width, test.split); got != test.want {
			t.Errorf("PITWALL_DIFF=%q width %d split %v: %d, want %d", test.setting, test.width, test.split, got, test.want)
		}
	}
}
