package changes

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestReviewingOneHunkLeavesOnlyTheOtherHunksToReview(t *testing.T) {
	f := newFixture(t)
	repo := sessionWithTwoHunks(t, f)
	session := NewSession("test", false, f.dirs)
	now := time.Now()
	a := fileNamed(t, session.Read(f.statusFile, now)[0].FilesSinceReview, "a.py")
	diff := FileDiff(a, ScopeSinceReview)
	if headings := hunkHeadings(FileDiffDocument(a, diff, session.ShownPath, 0, "")); strings.Join(headings, ",") != "### a.py:1,### a.py:22 line 21" {
		t.Fatalf("hunk headings = %v", headings)
	}
	reviewed, ok := WithHunkApplied(BaseContent(a), diff, 0)
	if !ok || !strings.Contains(reviewed, "line 2\nearly change\nline 4\n") || !strings.Contains(reviewed, "line 25\n") {
		t.Fatalf("with the first hunk applied = %q", reviewed)
	}
	blob := StoreContentBlob(repo.root, reviewed)
	if blob == "" || blob == StoreFileBlob(repo.root, "a.py") {
		t.Fatalf("blob = %q", blob)
	}
	if err := MarkReviewed(f.statusFile, map[FileKey]string{a.Key(): blob}); err != nil {
		t.Fatal(err)
	}

	a = fileNamed(t, session.Read(f.statusFile, now.Add(time.Second))[0].FilesSinceReview, "a.py")
	if a.Base != blob || a.Added != "1" || a.Removed != "1" || a.Reviewed || !a.EverReviewed {
		t.Errorf("a.py after its first hunk's review = %+v", *a)
	}
	diff = FileDiff(a, ScopeSinceReview)
	if !strings.Contains(diff, "+late change") || strings.Contains(diff, "early change") {
		t.Errorf("diff since the review = %q", diff)
	}
	if headings := hunkHeadings(FileDiffDocument(a, diff, session.ShownPath, 0, "")); strings.Join(headings, ",") != "### a.py:22 line 21" {
		t.Errorf("hunk headings = %v", headings)
	}
	reviewed, _ = WithHunkApplied(BaseContent(a), diff, 0)
	if StoreContentBlob(repo.root, reviewed) != StoreFileBlob(repo.root, "a.py") {
		t.Errorf("with the last hunk applied, a.py isn't as on disk: %q", reviewed)
	}
	if _, ok := WithHunkApplied(BaseContent(a), diff, 1); ok {
		t.Error("a hunk past the last applied")
	}
}

func hunkHeadings(document Document) []string {
	var headings []string
	for _, line := range strings.Split(document.Text, "\n") {
		if strings.HasPrefix(line, "### ") {
			headings = append(headings, line)
		}
	}
	return headings
}

func TestWithHunkApplied(t *testing.T) {
	for _, test := range []struct {
		name, content, diff, want string
	}{
		{"insertion after a line", "a\nb\n", "@@ -1,0 +2 @@\n+x\n", "a\nx\nb\n"},
		{"a new file", "", "--- /dev/null\n+++ b/n\n@@ -0,0 +1,2 @@\n+x\n+y\n", "x\ny\n"},
		{"a deletion", "a\nb\nc\n", "@@ -2 +1,0 @@\n-b\n", "a\nc\n"},
		{"no newline at the end of the new side", "a\nb\n", "@@ -1,2 +1,2 @@\n a\n-b\n+c\n\\ No newline at end of file\n", "a\nc"},
		{"no newline at the end of the old side", "a\nb", "@@ -1,2 +1,2 @@\n a\n-b\n\\ No newline at end of file\n+c\n", "a\nc\n"},
		{"the second of two hunks", "1\n2\n3\n4\n5\n6\n7\n8\n9\n", "@@ -1 +1 @@\n-1\n+one\n@@ -9 +9 @@\n-9\n+nine\n", "1\n2\n3\n4\n5\n6\n7\n8\nnine\n"},
	} {
		index := 0
		if test.name == "the second of two hunks" {
			index = 1
		}
		if got, ok := WithHunkApplied(test.content, test.diff, index); !ok || got != test.want {
			t.Errorf("%s: got %q, %v; want %q", test.name, got, ok, test.want)
		}
	}
	if _, ok := WithHunkApplied("a\n", "no hunks here\n", 0); ok {
		t.Error("a diff with no hunk applied")
	}
	if _, ok := WithHunkApplied("a\n", "@@ -1 +1 @@\n-a\n+b\n", -1); ok {
		t.Error("hunk -1 applied")
	}
}

func TestTheUncommittedScopeDiffsAgainstHead(t *testing.T) {
	f := newFixture(t)
	sessionWithChanges(t, f, "Add the parser")
	session := NewSession("test", false, f.dirs)
	files := FilesInScope(session.Read(f.statusFile, time.Now()), ScopeUncommitted)
	if len(files) != 2 || files[0].Path != "parser.py" || files[0].Base != "HEAD" || files[1].Path != "tests/notes.md" {
		t.Fatalf("files = %+v %+v", *files[0], *files[1])
	}
	if line := HeaderLine(ScopeUncommitted, files, 1, 0, nil, ""); line != "Uncommitted · 2 files ·"+Glue+"+1"+Glue+"−0 · Esc back to the status" {
		t.Errorf("status line = %q", line)
	}
	if diff := FileDiff(files[0], ScopeUncommitted); !strings.Contains(diff, "+three") || strings.Contains(diff, "+two") {
		t.Errorf("parser.py's diff = %q", diff)
	}
	if diff := FileDiff(files[1], ScopeUncommitted); !strings.Contains(diff, "+notes") {
		t.Errorf("notes.md's diff = %q", diff)
	}
	if BaseContent(files[1]) != "" || BaseContent(files[0]) != "one\ntwo\n" {
		t.Errorf("base contents = %q, %q", BaseContent(files[0]), BaseContent(files[1]))
	}
}

func TestStoreFileBlobsLeavesOutFilesThatAreGone(t *testing.T) {
	f := newFixture(t)
	repo := sessionWithTwoHunks(t, f)
	other := newRepo(t, repo.path("../other"), "main")
	other.write("c.txt", "c\n")
	files := []*ScopedFile{{Root: repo.root, Path: "a.py"}, {Root: repo.root, Path: "b.py"}, {Root: repo.root, Path: "gone.py"}, {Root: other.root, Path: "c.txt"}, {Root: repo.root, Path: "a.py"}}
	blobs := StoreFileBlobs(files)
	if len(blobs) != 3 {
		t.Fatalf("blobs = %v", blobs)
	}
	for _, key := range []FileKey{{repo.root, "a.py"}, {repo.root, "b.py"}, {other.root, "c.txt"}} {
		if blobs[key] == "" || blobs[key] != StoreFileBlob(key.Root, key.Path) {
			t.Errorf("blob of %v = %q", key, blobs[key])
		}
	}
	if StoreFileBlob(repo.root, "gone.py") != "" {
		t.Error("a blob for a file that is gone")
	}
}

func TestCommitBlobsAreTheFilesACommitTouchedAsItLeftThem(t *testing.T) {
	f := newFixture(t)
	repo := newRepo(t, filepath.Join(f.home, "repo"), "main")
	repo.write("kept.txt", "one\n")
	repo.write("deleted.txt", "gone soon\n")
	first := repo.commit("First")
	repo.write("kept.txt", "two\n")
	os.Remove(repo.path("deleted.txt"))
	commit := repo.commit("Second")
	repo.write("kept.txt", "three\n")
	blobs := CommitBlobs(repo.root, commit)
	if len(blobs) != 1 || blobs[FileKey{repo.root, "kept.txt"}] != strings.TrimSpace(repo.git("rev-parse", commit+":kept.txt")) {
		t.Errorf("blobs = %v", blobs)
	}
	blobs = CommitBlobs(repo.root, first)
	if len(blobs) != 2 || blobs[FileKey{repo.root, "deleted.txt"}] != strings.TrimSpace(repo.git("rev-parse", first+":deleted.txt")) {
		t.Errorf("the root commit's blobs = %v", blobs)
	}
}

func TestReviewedVersionsOfAMissingOrBrokenFileAreNone(t *testing.T) {
	f := newFixture(t)
	if got := ReviewedVersions(f.statusFile); len(got) != 0 {
		t.Errorf("reviewed = %v", got)
	}
	for _, text := range []string{"not json", "null", "[1]"} {
		writeFile(t, withSuffix(f.statusFile, ".reviewed"), text)
		if got := ReviewedVersions(f.statusFile); got == nil || len(got) != 0 {
			t.Errorf("reviewed from %q = %v", text, got)
		}
	}
	if err := MarkReviewed(f.statusFile, map[FileKey]string{{"/r", "p"}: "abc"}); err != nil {
		t.Fatal(err)
	}
	if text, _ := os.ReadFile(withSuffix(f.statusFile, ".reviewed")); string(text) != "{\n \"/r\\tp\": \"abc\"\n}" {
		t.Errorf(".reviewed = %q", text)
	}
}

func TestReviewingOneHunkOfAFileWithCRLFLineEndsKeepsThem(t *testing.T) {
	repo := newRepo(t, tempDir(t), "main")
	lines := make([]string, 30)
	for i := range lines {
		lines[i] = "line " + strconv.Itoa(i+1) + "\r\n"
	}
	repo.write("a.txt", strings.Join(lines, ""))
	start := repo.commit("Start")
	lines[2] = "early change\r\n"
	reviewedLines := slices.Clone(lines)
	lines[24] = "late change\r\n"
	repo.write("a.txt", strings.Join(lines, ""))
	file := &ScopedFile{Root: repo.root, Path: "a.txt", Base: start}
	reviewed, ok := WithHunkApplied(BaseContent(file), FileDiff(file, ScopeSinceReview), 0)
	if want := strings.Join(reviewedLines, ""); !ok || reviewed != want {
		t.Errorf("with the first hunk applied = %q, want %q", reviewed, want)
	}
}
