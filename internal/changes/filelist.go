package changes

import (
	"fmt"
	"maps"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// NarrowestSplitWidth is the width below which a list beside the diff or the plan leaves too little
// room for either, whatever /split says.
const NarrowestSplitWidth = 50

// FilesInScope is the files the scope shows, repo by repo, each repo's by path so Ctrl+N goes
// through them in the order of the tree; none for the commits scope.
func FilesInScope(repos []RepoChanges, scope Scope) []*ScopedFile {
	if scope == ScopeCommits {
		return nil
	}
	var files []*ScopedFile
	for _, repo := range repos {
		var inRepo []*ScopedFile
		switch scope {
		case ScopeSinceReview:
			inRepo = slices.Clone(repo.FilesSinceReview)
		case ScopeBranch:
			inRepo = slices.Clone(repo.BranchFiles)
		default:
			for _, file := range repo.Uncommitted {
				inRepo = append(inRepo, &ScopedFile{Root: repo.Root, Path: file.Path, Added: file.Added, Removed: file.Removed, Base: "HEAD"})
			}
		}
		slices.SortStableFunc(inRepo, func(a, b *ScopedFile) int { return strings.Compare(a.Path, b.Path) })
		files = append(files, inRepo...)
	}
	return files
}

// TreeRow is a row of a directory tree: a file, or a directory, whose path ends with /.
type TreeRow struct {
	Depth     int
	Name      string
	File      *ScopedFile
	Directory string
}

type treeNode struct {
	names   []string
	entries map[string]treeEntry
}

type treeEntry struct {
	file      *ScopedFile
	directory *treeNode
}

func (n *treeNode) set(name string, entry treeEntry) {
	if _, ok := n.entries[name]; !ok {
		n.names = append(n.names, name)
	}
	n.entries[name] = entry
}

func newTreeNode() *treeNode { return &treeNode{entries: map[string]treeEntry{}} }

// DirectoryTree is the files, sorted by path, as a tree; a directory whose only entry is another
// directory shares its row, as "a/b/".
func DirectoryTree(files []*ScopedFile) []TreeRow {
	tree := newTreeNode()
	for _, file := range files {
		parts := strings.Split(file.Path, "/")
		node := tree
		for _, directory := range parts[:len(parts)-1] {
			entry, ok := node.entries[directory+"/"]
			if !ok {
				entry = treeEntry{directory: newTreeNode()}
				node.set(directory+"/", entry)
			}
			node = entry.directory
		}
		node.set(parts[len(parts)-1], treeEntry{file: file})
	}
	var rows []TreeRow
	var walk func(node *treeNode, depth int, parent string)
	walk = func(node *treeNode, depth int, parent string) {
		for _, name := range node.names {
			entry := node.entries[name]
			if entry.file != nil {
				rows = append(rows, TreeRow{Depth: depth, Name: name, File: entry.file})
				continue
			}
			directory := entry.directory
			for len(directory.names) == 1 && directory.entries[directory.names[0]].directory != nil {
				name, directory = name+directory.names[0], directory.entries[directory.names[0]].directory
			}
			rows = append(rows, TreeRow{Depth: depth, Name: name, Directory: parent + name})
			walk(directory, depth+1, parent+name)
		}
	}
	walk(tree, 0, "")
	return rows
}

// FileListEntry is a row of the file list: a file, a directory, or when there are several repos a
// repo's heading, which has neither.
type FileListEntry struct {
	Root  string
	Depth int
	Name  string
	File  *ScopedFile
	// The directory's path, with its trailing /.
	Directory string
	// A folded directory or heading leaves out the rows under it.
	Folded bool
}

func (e FileListEntry) IsHeading() bool { return e.File == nil && e.Directory == "" }

// Key is what the row stands for: a file, a directory with its trailing /, or a heading's repo with
// path ""; ok is false for no row.
func (e FileListEntry) Key() (key FileKey, ok bool) {
	if e.File != nil {
		return e.File.Key(), true
	}
	return FileKey{e.Root, e.Directory}, e.Root != ""
}

// isInsideFold is whether a directory or repo folded in the file list folds the file or directory away.
func isInsideFold(key FileKey, folded map[FileKey]bool) bool {
	for folder := range folded {
		if key.IsUnder(folder) {
			return true
		}
	}
	return false
}

// FileListEntries is the rows of the file list, each repo's as a directory tree, leaving out what
// the directories and repos folded leave out.
func FileListEntries(files []*ScopedFile, folded map[FileKey]bool) []FileListEntry {
	var roots []string
	for _, file := range files {
		if !slices.Contains(roots, file.Root) {
			roots = append(roots, file.Root)
		}
	}
	if len(roots) == 1 && folded[FileKey{roots[0], ""}] {
		// A lone repo has no heading to open it from.
		folded = maps.Clone(folded)
		delete(folded, FileKey{roots[0], ""})
	}
	var entries []FileListEntry
	for _, root := range roots {
		if len(roots) > 1 {
			entries = append(entries, FileListEntry{Root: root, Name: filepath.Base(root), Folded: folded[FileKey{root, ""}]})
		}
		inRoot := slices.DeleteFunc(slices.Clone(files), func(file *ScopedFile) bool { return file.Root != root })
		for _, row := range DirectoryTree(inRoot) {
			entry := FileListEntry{root, row.Depth, row.Name, row.File, row.Directory, false}
			key, _ := entry.Key()
			if !isInsideFold(key, folded) {
				entry.Folded = folded[key]
				entries = append(entries, entry)
			}
		}
	}
	return entries
}

// FilesUnder is the files in the directory, given with its trailing /, or in the repo, given with path "".
func FilesUnder(files []*ScopedFile, directory FileKey) []*ScopedFile {
	var under []*ScopedFile
	for _, file := range files {
		if file.Root == directory.Root && strings.HasPrefix(file.Path, directory.Path) {
			under = append(under, file)
		}
	}
	return under
}

type FileListRowKind int

const (
	FileListRowRepo FileListRowKind = iota
	FileListRowDirectory
	FileListRowFile
	FileListRowReviewedFile
	FileListRowNoFiles
	FileListRowHiddenRepos
)

// FileListRow is a row of the file list as drawn, but for which row is current.
type FileListRow struct {
	Text  string
	Kind  FileListRowKind
	Entry FileListEntry
}

// FileListRows is the Changes tab's list of files as a directory tree, width wide: ● on one changed
// since its review, ✓ on one reviewed as it is, or on a directory all of whose files are, each file
// with its counts; under a heading per repo when there are several. A folded directory or heading
// shows how many files it folds away.
func FileListRows(files []*ScopedFile, folded map[FileKey]bool, width int) []FileListRow {
	var rows []FileListRow
	for _, entry := range FileListEntries(files, folded) {
		indent := strings.Repeat("  ", entry.Depth)
		foldedCount := ""
		if entry.Folded {
			count := len(FilesUnder(files, FileKey{entry.Root, entry.Directory}))
			foldedCount = fmt.Sprintf(" ▸ %d file%s", count, plural(count))
		}
		var row FileListRow
		switch {
		case entry.IsHeading():
			row = FileListRow{" " + entry.Name + foldedCount, FileListRowRepo, entry}
		case entry.File == nil:
			mark := "✓"
			for _, file := range FilesUnder(files, FileKey{entry.Root, entry.Directory}) {
				if !file.Reviewed {
					mark = " "
				}
			}
			row = FileListRow{" " + mark + " " + indent + entry.Name + foldedCount, FileListRowDirectory, entry}
		default:
			file := entry.File
			mark, kind, tail := " ", FileListRowFile, " ·"+Glue+file.Counts()
			if file.Reviewed {
				mark, kind, tail = "✓", FileListRowReviewedFile, " · reviewed"
			} else if file.EverReviewed {
				mark = "●"
			}
			room := width - runeCount(indent) - runeCount(tail) - 3
			shownName := entry.Name
			if runeCount(shownName) > room {
				shownName = "…" + suffixRunes(entry.Name, max(room-1, 1))
			}
			row = FileListRow{" " + mark + " " + indent + shownName + tail, kind, entry}
		}
		row.Text = prefixRunes(row.Text, width)
		rows = append(rows, row)
	}
	if len(rows) == 0 {
		return []FileListRow{{Text: " No files", Kind: FileListRowNoFiles}}
	}
	return rows
}

// OpenedChange is a commit opened from the changes, or with Commit "" a repo's uncommitted changes.
type OpenedChange struct {
	Root   string
	Commit string
}

func plural(count int) string {
	if count == 1 {
		return ""
	}
	return "s"
}

// HeaderLine is the line above the changes, or an opened commit, without its indent: what is shown,
// how many comments the agent hasn't answered, how to leave. title stands in for the scope's own.
func HeaderLine(scope Scope, files []*ScopedFile, repoCount, commentCount int, opened *OpenedChange, title string) string {
	var parts []string
	switch {
	case opened != nil && opened.Commit != "":
		parts = []string{"Commit " + opened.Commit}
	case opened != nil:
		parts = []string{"Uncommitted in " + filepath.Base(opened.Root)}
	case scope == ScopeCommits:
		parts = []string{fmt.Sprintf("Commits in %d repo%s · Enter opens one", repoCount, plural(repoCount))}
	default:
		added, removed := 0, 0
		for _, file := range files {
			added += countValue(file.Added)
			removed += countValue(file.Removed)
		}
		if title == "" {
			title = scope.Title()
		}
		parts = []string{fmt.Sprintf("%s · %d file%s ·%s+%d%s−%d", title, len(files), plural(len(files)), Glue, added, Glue, removed)}
	}
	if commentCount > 0 {
		parts = append(parts, fmt.Sprintf("%d open comment%s", commentCount, plural(commentCount)))
	}
	if opened != nil {
		parts = append(parts, "Esc back to the list")
	} else {
		parts = append(parts, "Esc back to the status")
	}
	return strings.Join(parts, " · ")
}

// countValue is the number text is, if it is all digits; else 0.
func countValue(text string) int {
	if !isDigits(text) {
		return 0
	}
	value, _ := strconv.Atoi(text)
	return value
}

func isDigits(text string) bool {
	return text != "" && strings.Trim(text, "0123456789") == ""
}

func baseRefs(branchRanges map[string]BranchRange) []string {
	var refs []string
	for _, branchRange := range branchRanges {
		if branchRange.BaseCommit != "" && !slices.Contains(refs, branchRange.BaseRef) {
			refs = append(refs, branchRange.BaseRef)
		}
	}
	slices.Sort(refs)
	return refs
}

// CommitRangeName is the base and source a chosen range compares, as a comment names them: main..feature-x,
// with exact when it diffs from the base itself; "" for a range left at the defaults.
func (b BranchRange) CommitRangeName() string {
	if !b.Chosen {
		return ""
	}
	source := b.Source
	if source == "" {
		source = WorkingCopy
	}
	name := b.BaseRef + ".." + source
	if b.Exact {
		name += " exact"
	}
	return name
}

// BranchScopeTitle is what the Branch scope compares: "Since main" with the defaults, each chosen
// range, main..feature-x, and each repo that lacks its base.
func BranchScopeTitle(branchRanges map[string]BranchRange) string {
	var parts []string
	defaults := map[string]BranchRange{}
	for root, branchRange := range branchRanges {
		if !branchRange.Chosen {
			defaults[root] = branchRange
		}
	}
	if refs := baseRefs(defaults); len(refs) > 0 {
		parts = append(parts, "Since "+strings.Join(refs, ", "))
	}
	var ranges []string
	for _, branchRange := range branchRanges {
		if branchRange.BaseCommit != "" && branchRange.Chosen && !slices.Contains(ranges, branchRange.CommitRangeName()) {
			ranges = append(ranges, branchRange.CommitRangeName())
		}
	}
	slices.Sort(ranges)
	parts = append(parts, ranges...)
	for _, root := range slices.SortedFunc(maps.Keys(branchRanges), comparePaths) {
		if branchRange := branchRanges[root]; branchRange.BaseCommit == "" {
			parts = append(parts, "No "+branchRange.MissingRevision+" in "+filepath.Base(root))
		}
	}
	return strings.Join(parts, " · ")
}

// EmptyScopeText is what the Changes tab shows in place of a diff when the scope has no file.
func EmptyScopeText(scope Scope, allReviewed bool, branchRanges map[string]BranchRange) string {
	switch {
	case allReviewed:
		return "Everything is reviewed."
	case scope == ScopeSinceReview:
		return "Nothing changed since the session started."
	case scope == ScopeUncommitted:
		return "Nothing uncommitted."
	}
	if refs := baseRefs(branchRanges); len(refs) > 0 {
		return "Nothing differs from " + strings.Join(refs, ", ") + "."
	}
	return "No repo has a base to compare with; /base names one."
}

// ChangesListWidth is how wide the file list beside the diff is, 0 when it isn't there: as /split
// set it, else, with splitView nil, as ListBesideDiff says.
func ChangesListWidth(width int, splitView *bool) int {
	beside := ListBesideDiff(width)
	if splitView != nil {
		beside = *splitView && width >= NarrowestSplitWidth
	}
	if !beside {
		return 0
	}
	return max(width/3, min(24, width/2))
}

// ListBesideDiff is whether the Changes tab shows the file list beside the diff: from 120
// columns, or as PITWALL_DIFF says.
func ListBesideDiff(width int) bool {
	setting := os.Getenv("PITWALL_DIFF")
	if setting == "wide" || setting == "narrow" {
		return setting == "wide"
	}
	threshold := 120
	if isDigits(setting) {
		var err error
		if threshold, err = strconv.Atoi(setting); err != nil {
			threshold = math.MaxInt
		}
	}
	return width >= threshold
}

var (
	commitFileTargetPattern = regexp.MustCompile(`^(@commit [^` + pythonSpace + `]+ [^:` + pythonSpace + `]+)(:[^` + pythonSpace + `]*) ?(.*)`)
	reviewTargetPattern     = regexp.MustCompile(`^(@(?:file|uncommitted|repo) [^:` + pythonSpace + `]+|@commit [^` + pythonSpace + `]+)([^` + pythonSpace + `]*) ?(.*)`)
)

// ReviewTarget is a file, commit or repo that comments on the changes are on, and those comments.
type ReviewTarget struct {
	Place    string
	Comments []ReviewComment
}

type ReviewComment struct {
	// Which of the requests given it is.
	Request int
	Text    string
}

// GroupReviewComments is the comments among requests on the changes, grouped by the file or commit they
// are on, for the Review list under the status.
func GroupReviewComments(requests []string) []ReviewTarget {
	var places []ReviewTarget
	for i, request := range requests {
		found := commitFileTargetPattern.FindStringSubmatch(request)
		if found == nil {
			found = reviewTargetPattern.FindStringSubmatch(request)
		}
		if found == nil {
			continue
		}
		place := strings.Replace(strings.TrimPrefix(found[1], "@"), "file ", "", 1)
		comment := ReviewComment{i, strip(found[2] + " " + found[3])}
		at := slices.IndexFunc(places, func(known ReviewTarget) bool { return known.Place == place })
		if at < 0 {
			places, at = append(places, ReviewTarget{Place: place}), len(places)
		}
		places[at].Comments = append(places[at].Comments, comment)
	}
	return places
}
