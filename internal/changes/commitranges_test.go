package changes

import (
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// forkedRepo is a repo on feature, forked from main at v1, which has moved on since: feature
// changed a.txt, main added b.txt, and a.txt is changed again on disk.
func forkedRepo(t *testing.T, f fixture, name string) (repo *testRepo, fork, featureHead string) {
	t.Helper()
	repo = newRepo(t, filepath.Join(f.home, name), "main")
	repo.write("a.txt", "one\n")
	fork = repo.commit("Before the fork")
	repo.git("tag", "v1")
	repo.git("checkout", "-q", "-b", "feature")
	repo.write("a.txt", "one\ntwo\n")
	featureHead = repo.commit("On feature")
	repo.git("checkout", "-q", "main")
	repo.write("b.txt", "main's\n")
	repo.commit("On main")
	repo.git("checkout", "-q", "feature")
	repo.write("a.txt", "one\ntwo\nthree\n")
	return repo, fork, featureHead
}

func recordEditsIn(t *testing.T, f fixture, repos ...*testRepo) {
	t.Helper()
	starts := map[string]string{}
	var records []any
	for _, repo := range repos {
		starts[repo.root] = repo.head()
		records = append(records, map[string]any{
			"cwd": repo.root, "timestamp": "2026-12-07T10:00:00Z",
			"message": map[string]any{"content": []any{toolUse("Edit", repo.path("a.txt"))}},
		})
	}
	f.writeStarts(t, starts)
	f.writeTranscript(t, records...)
}

func chooseRange(t *testing.T, f fixture, root string, change func(*ChosenRange)) {
	t.Helper()
	if err := ChangeChosenRange(f.statusFile, root, change); err != nil {
		t.Fatal(err)
	}
}

func filePaths(files []*ScopedFile) []string {
	var paths []string
	for _, file := range files {
		paths = append(paths, file.Path)
	}
	return paths
}

func TestRevisionsListsBranchesThenTagsThenRecentCommits(t *testing.T) {
	f := newFixture(t)
	repo, _, featureHead := forkedRepo(t, f, "repo")
	revisions := Revisions(repo.root)
	short := func(revision string) string { return strings.TrimSpace(repo.git("rev-parse", "--short", revision)) }
	// The branches, most recently committed to first, may come in either order within the second the test takes.
	want := []Revision{{"v1", "tag"}, {short(featureHead), "On feature"}, {short("v1"), "Before the fork"}}
	if len(revisions) != 5 || !slices.Contains(revisions[:2], Revision{"main", "branch"}) || !slices.Contains(revisions[:2], Revision{"feature", "branch"}) || !slices.Equal(revisions[2:], want) {
		t.Errorf("revisions = %+v", revisions)
	}
}

func TestTheBranchScopeDiffsFromTheForkWithMainUntilARangeIsChosen(t *testing.T) {
	f := newFixture(t)
	repo, fork, featureHead := forkedRepo(t, f, "repo")
	recordEditsIn(t, f, repo)
	session := NewSession("test", false, f.dirs)
	now := time.Now()
	read := func(at time.Duration) ([]*ScopedFile, BranchRange) {
		t.Helper()
		files := FilesInScope(session.Read(f.statusFile, now.Add(at)), ScopeBranch)
		return files, session.Snapshot().BranchRanges[repo.root]
	}
	// Nothing chosen: from where HEAD forked from main to the files on disk.
	files, base := read(0)
	if base != (BranchRange{BaseRef: "main", BaseCommit: fork}) || !slices.Equal(filePaths(files), []string{"a.txt"}) || BranchScopeTitle(map[string]BranchRange{repo.root: base}) != "Since main" {
		t.Fatalf("files %v, base %+v", filePaths(files), base)
	}
	if diff := FileDiff(files[0], ScopeBranch); !strings.Contains(diff, "+three") {
		t.Errorf("diff = %q", diff)
	}
	// A branch as source: its commit, not the files on disk; from the merge base, so main's b.txt isn't in it.
	chooseRange(t, f, repo.root, func(r *ChosenRange) { r.Source = "feature" })
	files, base = read(time.Second)
	if base.SourceCommit != featureHead || base.BaseCommit != fork || !slices.Equal(filePaths(files), []string{"a.txt"}) || base.CommitRangeName() != "main..feature" {
		t.Fatalf("files %v, base %+v", filePaths(files), base)
	}
	if diff := FileDiff(files[0], ScopeBranch); !strings.Contains(diff, "+two") || strings.Contains(diff, "+three") {
		t.Errorf("diff = %q", diff)
	}
	// Exact: from main itself, so b.txt, which feature lacks, shows as removed.
	chooseRange(t, f, repo.root, func(r *ChosenRange) { r.Exact = true })
	files, base = read(2 * time.Second)
	if base.BaseCommit != strings.TrimSpace(repo.git("rev-parse", "main")) || !slices.Equal(filePaths(files), []string{"a.txt", "b.txt"}) || base.CommitRangeName() != "main..feature exact" {
		t.Fatalf("files %v, base %+v", filePaths(files), base)
	}
	// A tag and a hash as the base, the working copy as the source again.
	chooseRange(t, f, repo.root, func(r *ChosenRange) { *r = ChosenRange{Base: "v1", Source: WorkingCopy} })
	if files, base = read(3 * time.Second); base.BaseCommit != fork || base.SourceCommit != "" || base.CommitRangeName() != "v1..working-copy" || len(files) != 1 {
		t.Fatalf("files %v, base %+v", filePaths(files), base)
	}
	if diff := FileDiff(files[0], ScopeBranch); !strings.Contains(diff, "+two") || !strings.Contains(diff, "+three") {
		t.Errorf("diff = %q", diff)
	}
	chooseRange(t, f, repo.root, func(r *ChosenRange) { r.Base = featureHead[:7] })
	if files, base = read(4 * time.Second); base.BaseCommit != featureHead || len(files) != 1 {
		t.Fatalf("files %v, base %+v", filePaths(files), base)
	}
	if diff := FileDiff(files[0], ScopeBranch); strings.Contains(diff, "+two") || !strings.Contains(diff, "+three") {
		t.Errorf("diff = %q", diff)
	}
	// A source that isn't there is named as lacking.
	chooseRange(t, f, repo.root, func(r *ChosenRange) { r.Source = "nowhere" })
	if files, base = read(5 * time.Second); base.BaseCommit != "" || len(files) != 0 || BranchScopeTitle(map[string]BranchRange{repo.root: base}) != "No nowhere in repo" {
		t.Fatalf("files %v, base %+v", filePaths(files), base)
	}
	// The range is kept for a new session, as after a restart.
	chooseRange(t, f, repo.root, func(r *ChosenRange) { r.Source = "feature" })
	session = NewSession("test", false, f.dirs)
	if _, base = read(6 * time.Second); base.CommitRangeName() != featureHead[:7]+"..feature" {
		t.Errorf("base after a restart = %+v", base)
	}
}

func TestEachRepoKeepsItsOwnRange(t *testing.T) {
	f := newFixture(t)
	one, _, _ := forkedRepo(t, f, "one")
	two, _, _ := forkedRepo(t, f, "two")
	recordEditsIn(t, f, one, two)
	chooseRange(t, f, two.root, func(r *ChosenRange) { r.Source = "feature"; r.Exact = true })
	session := NewSession("test", false, f.dirs)
	repos := session.Read(f.statusFile, time.Now())
	bases := session.Snapshot().BranchRanges
	if bases[one.root].Chosen || bases[two.root].CommitRangeName() != "main..feature exact" {
		t.Errorf("bases = %+v", bases)
	}
	if title := BranchScopeTitle(bases); title != "Since main · main..feature exact" {
		t.Errorf("title = %q", title)
	}
	if paths := filePaths(FilesInScope(repos, ScopeBranch)); !slices.Equal(paths, []string{"a.txt", "a.txt", "b.txt"}) {
		t.Errorf("files = %v", paths)
	}
}

func TestARangeReviewHoldsUntilTheBaseOrSourceMoves(t *testing.T) {
	f := newFixture(t)
	repo, _, _ := forkedRepo(t, f, "repo")
	recordEditsIn(t, f, repo)
	chooseRange(t, f, repo.root, func(r *ChosenRange) { r.Source = "feature" })
	session := NewSession("test", false, f.dirs)
	now := time.Now()
	files := FilesInScope(session.Read(f.statusFile, now), ScopeBranch)
	if err := MarkCommitRangeReviewed(f.statusFile, files); err != nil {
		t.Fatal(err)
	}
	// Reviewed, and still listed; the review of the file on disk is apart from it.
	files = FilesInScope(session.Read(f.statusFile, now.Add(time.Second)), ScopeBranch)
	if len(files) != 1 || !files[0].Reviewed || len(ReviewedVersions(f.statusFile)) != 0 {
		t.Fatalf("files = %+v", files)
	}
	repo.write("c.txt", "more\n")
	repo.commit("Feature moves on")
	files = FilesInScope(session.Read(f.statusFile, now.Add(2*time.Second)), ScopeBranch)
	if !slices.Equal(filePaths(files), []string{"a.txt", "c.txt"}) || files[0].Reviewed {
		t.Errorf("after feature moved: %+v", files)
	}
}

func TestAJJRepoOffersBookmarksAndTakesJJRevisions(t *testing.T) {
	if _, err := exec.LookPath("jj"); err != nil {
		t.Skip("no jj")
	}
	f := newFixture(t)
	repo, fork, featureHead := forkedRepo(t, f, "repo")
	jj := func(args ...string) {
		t.Helper()
		cmd := exec.Command("jj", args...)
		cmd.Dir = repo.root
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("jj %v: %v\n%s", args, err, output)
		}
	}
	jj("git", "init", "--colocate")
	jj("bookmark", "create", "-r", "v1", "only-in-jj")
	repo.git("branch", "git-only")
	revisions := Revisions(repo.root)
	if !slices.Equal(revisions[:4], []Revision{{"git-only", "branch"}, {"feature", "bookmark"}, {"main", "bookmark"}, {"only-in-jj", "bookmark"}}) {
		t.Errorf("revisions = %+v", revisions)
	}
	recordEditsIn(t, f, repo)
	// A revset git can't read.
	chooseRange(t, f, repo.root, func(r *ChosenRange) { *r = ChosenRange{Base: "only-in-jj", Source: "heads(::feature)", Exact: true} })
	session := NewSession("test", false, f.dirs)
	repos := session.Read(f.statusFile, time.Now())
	if base := session.Snapshot().BranchRanges[repo.root]; base.BaseCommit != fork || base.SourceCommit != featureHead {
		t.Errorf("base = %+v", base)
	}
	if files := FilesInScope(repos, ScopeBranch); len(files) != 1 || !strings.Contains(FileDiff(files[0], ScopeBranch), "+two") {
		t.Errorf("files = %+v", files)
	}
}
