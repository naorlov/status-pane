package ui

import (
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"pitwall/internal/changes"
)

// A reviewed file leaves Since review this long after its review, unless it is the one shown.
const reviewedFileStaysListedFor = 15 * time.Second

// readChangesFiles works out the files the scope lists and the one whose diff is shown.
func (m *Model) readChangesFiles(f *frame, snapshot changes.Snapshot) {
	if m.tab == "Changes" && m.changesScope != changes.ScopeCommits {
		f.filesInScope = changes.FilesInScope(snapshot.Repos, m.changesScope)
		if m.changesScope == changes.ScopeSinceReview {
			var listed []*changes.ScopedFile
			for _, file := range f.filesInScope {
				key := file.Key()
				if !file.Reviewed || m.currentFile != nil && key == *m.currentFile || time.Since(m.reviewedAt[key]) < reviewedFileStaysListedFor {
					listed = append(listed, file)
				}
			}
			f.allReviewed, f.filesInScope = len(f.filesInScope) > 0 && len(listed) == 0, listed
		}
		for _, file := range f.filesInScope {
			f.fileKeys = append(f.fileKeys, file.Key())
		}
		if m.currentFile == nil || !slices.Contains(f.fileKeys, *m.currentFile) {
			m.currentFile = nil
			for _, file := range f.filesInScope {
				if !file.Reviewed {
					m.currentFile = new(file.Key())
					break
				}
			}
			if m.currentFile == nil && len(f.fileKeys) > 0 {
				m.currentFile = new(f.fileKeys[0])
			}
		}
		if m.currentFile != nil {
			f.shownFile = f.filesInScope[slices.Index(f.fileKeys, *m.currentFile)]
		}
	}
	if m.currentDirectory != nil && !(m.fileListFocused && len(changes.FilesUnder(f.filesInScope, *m.currentDirectory)) > 0) {
		m.currentDirectory = nil
	}
}

// changesDocument is what the Changes tab shows: an opened commit, the shown file's diff, or the graph of commits.
func (m *Model) changesDocument(f *frame, snapshot changes.Snapshot, width int) changes.Document {
	switch {
	case m.openedChange != nil:
		// A commit's diff never changes; the uncommitted one is read again at most once a second.
		opened, ok := m.openedDiffs[*m.openedChange]
		if !ok || m.openedChange.Commit == "" && time.Since(opened.readAt) > time.Second {
			opened = openedDiff{time.Now(), changes.DiffDocument(m.openedChange.Root, m.openedChange.Commit, m.changes.ShownPath)}
			m.openedDiffs[*m.openedChange] = opened
		}
		return opened.document
	case !snapshot.HasRead:
		return changes.Document{Text: "Reading the session's changes…"}
	case m.changesScope != changes.ScopeCommits && f.shownFile == nil:
		return changes.Document{Text: changes.EmptyScopeText(m.changesScope, f.allReviewed, snapshot.BranchBases)}
	case m.changesScope != changes.ScopeCommits:
		// Read again only after the changes are; a file's diff is one git call.
		// Each half of a side-by-side row: the diff's width, less the gutter, the code indent and the divider.
		halfWidth := 0
		if m.sideBySide {
			halfWidth = (width - changes.ChangesListWidth(width, m.splitView) - LabelGutterWidth - 4 - len([]rune(changes.SideBySideDivider))) / 2
		}
		key := fileDiffKey{m.changesScope, *m.currentFile, snapshot.Generation, halfWidth}
		if m.fileDiff == nil || m.fileDiff.key != key {
			diff := changes.FileDiff(f.shownFile, m.changesScope)
			m.fileDiff = &cachedFileDiff{key, changes.FileDiffDocument(f.shownFile, diff, m.changes.ShownPath, halfWidth)}
		}
		return m.fileDiff.document
	}
	opened := slices.Sorted(maps.Keys(m.openedCommits))
	key := commitGraphKey{snapshot.Generation, strings.Join(opened, " ")}
	if m.graphKey == nil || *m.graphKey != key {
		var withCommits []changes.RepoChanges
		for _, repo := range snapshot.Repos {
			if len(repo.Commits) > 0 {
				withCommits = append(withCommits, repo)
			}
		}
		m.graphKey, m.graph = &key, changes.CommitGraphDocument(withCommits, snapshot.StartCommits, m.openedCommits, m.changes.ShownPath)
	}
	document := m.graph.Document
	if document.Text == "" {
		document.Text = changes.NoChangesText(m.agent.AgentName())
	}
	return document
}

// changesHeaderLine is the line above the changes: what they are, how many comments wait, how to leave.
func (m *Model) changesHeaderLine(f *frame, snapshot changes.Snapshot, commentCount int) []HeaderRow {
	repoCount := 0
	for _, repo := range snapshot.Repos {
		if len(repo.Commits) > 0 {
			repoCount++
		}
	}
	title := ""
	if m.changesScope == changes.ScopeBranch {
		title = changes.BranchScopeTitle(snapshot.BranchBases)
	}
	line := changes.HeaderLine(m.changesScope, f.filesInScope, repoCount, commentCount, m.openedChange, title)
	return []HeaderRow{{{strings.Repeat(" ", LabelGutterWidth) + line, Bold}}}
}

// drawFileList draws the Changes tab's list of files from row top, scrolled to keep the current one
// in the middle; and keeps what each row drawn stands for, so a click can pick a file or directory.
func (m *Model) drawFileList(f *frame, top, listWidth, listHeight int) {
	var current *changes.FileKey
	if !m.tabsFocused {
		current = m.currentDirectory
		if current == nil {
			current = m.currentFile
		}
	}
	rows := changes.FileListRows(f.filesInScope, listWidth)
	currentRow := 0
	attrs := make([]Attr, len(rows))
	for i, row := range rows {
		switch row.Kind {
		case changes.FileListRowRepo:
			attrs[i] = Bold | Underline
		case changes.FileListRowDirectory, changes.FileListRowReviewedFile, changes.FileListRowNoFiles:
			attrs[i] = Dim
		}
		if key, ok := row.Entry.Key(); ok && current != nil && key == *current {
			attrs[i], currentRow = Bold, i
			if m.fileListFocused {
				attrs[i] = Reverse
			}
		}
	}
	first := max(0, min(currentRow-listHeight/2, len(rows)-listHeight))
	for y, row := range rows[first:min(first+listHeight, len(rows))] {
		var key *changes.FileKey
		if found, ok := row.Entry.Key(); ok {
			key = &found
		}
		f.shownRowKeys = append(f.shownRowKeys, key)
		f.screen.AddNStr(top+y, 0, leftJustify(row.Text, listWidth), listWidth, attrs[first+y])
	}
}

// fileListRowKeys are what the file list's rows stand for, files and directories, leaving out repos' headings.
func fileListRowKeys(files []*changes.ScopedFile) []changes.FileKey {
	var keys []changes.FileKey
	for _, entry := range changes.FileListEntries(files) {
		if key, ok := entry.Key(); ok {
			keys = append(keys, key)
		}
	}
	return keys
}

func (m *Model) markReviewedNow(versions map[changes.FileKey]string) {
	changes.MarkReviewed(m.path, versions)
	for key := range versions {
		m.reviewedAt[key] = time.Now()
	}
}

// markFilesReviewed makes the files as they are on disk their last review, shown so before the next read.
func (m *Model) markFilesReviewed(files []*changes.ScopedFile) {
	blobs := changes.StoreFileBlobs(files)
	for _, file := range files {
		if blob, ok := blobs[file.Key()]; ok {
			file.Base, file.Added, file.Removed, file.Reviewed, file.EverReviewed = blob, "0", "0", true, true
		}
	}
	m.markReviewedNow(blobs)
	m.changes.MarkStale()
}

// selectedChangeLine is what the selected line of the changes is.
func (f *frame) selectedChangeLine(selected int) (changes.ChangeLine, bool) {
	if selected < 0 || selected >= len(f.plan.SelectableLines) {
		return changes.ChangeLine{}, false
	}
	return changes.SelectedChangeLine(f.changeLines, f.plan.SelectableLines, f.plan.HeadingOf, selected)
}

// canOpen is whether Enter on the line opens something: a commit, or the uncommitted changes.
func (f *frame) canOpen(selected int) bool {
	line, ok := f.selectedChangeLine(selected)
	return ok && line.CanOpen
}

// selectedCommit is the commit a row of the graph starts, "" for any other line.
func (f *frame) selectedCommit(selected int) string {
	if line, ok := f.selectedChangeLine(selected); ok && line.CanOpen {
		return line.Commit
	}
	return ""
}

// openChange opens the commit, or the uncommitted changes, a line of the changes names, at its file.
func (m *Model) openChange(line changes.ChangeLine) {
	m.openedChange, m.selectedBeforeOpen, m.selected, m.scroll = &changes.OpenedChange{Root: line.Root, Commit: line.Commit}, m.selected, 0, 0
	m.pendingSelectedLine, m.scrollToSelection = "", true
	if line.Path != "" {
		m.pendingSelectedLine = "## " + line.Path
	}
}

// markSelectionReviewed marks reviewed what Ctrl+Y is on: the hunk selected in a file's diff since its markSelectionReviewed, which
// selects the next; else the file shown, or the directory picked, which shows the next not reviewed;
// else in the graph the commit selected or opened, each of its files as it was in it.
func (m *Model) markSelectionReviewed() {
	f := &m.frame
	items := f.plan.SelectableLines
	hunks := 0
	for i, item := range items {
		if strings.HasPrefix(item, "### ") && i <= m.selected {
			hunks++
		}
	}
	reviewed, ok := "", false
	if f.shownFile != nil && m.openedChange == nil && m.changesScope == changes.ScopeSinceReview && !m.fileListFocused && f.selecting && hunks > 0 {
		reviewed, ok = changes.WithHunkApplied(changes.BaseContent(f.shownFile), changes.FileDiff(f.shownFile, m.changesScope), hunks-1)
	}
	blob := ""
	if ok {
		blob = changes.StoreContentBlob(f.shownFile.Root, reviewed)
		ok = blob != changes.StoreFileBlob(f.shownFile.Root, f.shownFile.Path)
	}
	switch {
	case ok:
		// The hunk under the selection, applied to the file's last review, becomes its review; the next hunk is selected.
		m.markReviewedNow(map[changes.FileKey]string{*m.currentFile: blob})
		f.shownFile.Base, f.shownFile.EverReviewed = blob, true
		m.fileDiff, m.pendingHunkIndex, m.scrollToSelection, m.selectionToTop = nil, new(hunks-1), true, true
	case f.shownFile != nil && m.openedChange == nil:
		// The files as they are on disk become their last review, and the next file not yet reviewed is shown.
		reviewing := []*changes.ScopedFile{f.shownFile}
		if m.currentDirectory != nil {
			reviewing = changes.FilesUnder(f.filesInScope, *m.currentDirectory)
		}
		m.markFilesReviewed(reviewing)
		m.currentDirectory = nil
		index := slices.Index(f.fileKeys, reviewing[len(reviewing)-1].Key())
		for i := 1; i < len(f.fileKeys); i++ {
			if next := (index + i) % len(f.fileKeys); !f.filesInScope[next].Reviewed {
				m.currentFile = new(f.fileKeys[next])
				break
			}
		}
		m.selected, m.scroll, m.scrollToSelection = 0, 0, true
	case m.changesScope == changes.ScopeCommits && len(items) > 0:
		// Every file a commit touched, as it was in that commit.
		line, found := f.selectedChangeLine(m.selected)
		if m.openedChange != nil {
			line, found = changes.ChangeLine{Root: m.openedChange.Root, Commit: m.openedChange.Commit, CanOpen: true}, true
		}
		if found && line.CanOpen && line.Commit != "" {
			m.markReviewedNow(changes.CommitBlobs(line.Root, line.Commit))
		}
	}
	m.changes.MarkStale()
}

// changesReference is the reference a request typed with the file list focused is sent with: the
// file shown, or the directory picked.
func (m *Model) changesReference(f *frame) string {
	commented := filepath.Join(f.shownFile.Root, f.shownFile.Path)
	slash := ""
	if m.currentDirectory != nil {
		commented, slash = filepath.Join(m.currentDirectory.Root, m.currentDirectory.Path), "/"
	}
	return "@file " + m.changes.ShownPath(commented) + slash + " "
}
