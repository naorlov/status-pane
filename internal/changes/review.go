package changes

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"pitwall/internal/state"
)

// ReviewedVersions is the blob of each file as last reviewed, by "<repo root>\t<path>", from
// <session id>.reviewed beside the status file.
func ReviewedVersions(statusFile string) map[string]string {
	reviewed := map[string]string{}
	text, err := os.ReadFile(state.SessionFile(statusFile, "reviewed"))
	if err != nil || json.Unmarshal(text, &reviewed) != nil || reviewed == nil {
		return map[string]string{}
	}
	return reviewed
}

// MarkReviewed records each file's blob as its last reviewed version.
func MarkReviewed(statusFile string, versions map[FileKey]string) error {
	reviewed := ReviewedVersions(statusFile)
	for key, blob := range versions {
		reviewed[key.Root+"\t"+key.Path] = blob
	}
	return writeJSON(state.SessionFile(statusFile, "reviewed"), reviewed)
}

// writeJSON writes value as Python's json.dumps(value, indent=1) would, but for the order of keys.
func writeJSON(path string, value any) error {
	var text bytes.Buffer
	encoder := json.NewEncoder(&text)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", " ")
	if err := encoder.Encode(value); err != nil {
		return err
	}
	return os.WriteFile(path, bytes.TrimSuffix(text.Bytes(), []byte("\n")), 0o644)
}

// StoreContentBlob is the blob of content, stored in the repo so a diff can start from it.
func StoreContentBlob(root, content string) string {
	return strings.TrimSpace(runGit(root, content, 5*time.Second, "hash-object", "-w", "--stdin"))
}

// StoreFileBlob is the blob of the file as it is on disk, stored so a later diff can start from
// it; "" if it is gone.
func StoreFileBlob(root, path string) string {
	if !isFile(filepath.Join(root, path)) {
		return ""
	}
	return strings.TrimSpace(Git(root, "hash-object", "-w", "--", path))
}

// StoreFileBlobs is StoreFileBlob for many files, one git call per repo; files that are gone
// are left out.
func StoreFileBlobs(files []*ScopedFile) map[FileKey]string {
	pathsByRoot := map[string][]string{}
	for _, file := range files {
		if !slices.Contains(pathsByRoot[file.Root], file.Path) {
			pathsByRoot[file.Root] = append(pathsByRoot[file.Root], file.Path)
		}
	}
	blobs := map[FileKey]string{}
	for root, paths := range pathsByRoot {
		slices.Sort(paths)
		paths = slices.DeleteFunc(paths, func(path string) bool { return !isFile(filepath.Join(root, path)) })
		stored := strings.Fields(runGit(root, strings.Join(paths, "\n"), 10*time.Second, "hash-object", "-w", "--stdin-paths"))
		if len(stored) != len(paths) {
			continue
		}
		for i, path := range paths {
			blobs[FileKey{root, path}] = stored[i]
		}
	}
	return blobs
}

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

// storedBlobs are which of the objects are blobs stored in the repo, read in one git call.
func storedBlobs(root string, objects []string) map[string]bool {
	stored := map[string]bool{}
	if len(objects) == 0 {
		return stored
	}
	// One line for each object asked about, in order: "<object> blob <size>", or "<object> missing".
	lines := strings.Split(strings.TrimSpace(runGit(root, strings.Join(objects, "\n")+"\n", 10*time.Second, "cat-file", "--batch-check")), "\n")
	for i, line := range lines {
		if fields := strings.Fields(line); i < len(objects) && len(fields) > 1 && fields[1] == "blob" {
			stored[objects[i]] = true
		}
	}
	return stored
}

func isBlob(root, object string) bool {
	return strings.TrimSpace(Git(root, "cat-file", "-t", object)) == "blob"
}

// FileDiff is the file's diff: against HEAD for the uncommitted scope, else from its base to what is
// on disk.
func FileDiff(file *ScopedFile, scope Scope) string {
	root, path := file.Root, file.Path
	if file.Source != "" {
		return gitVerbatim(root, "diff", file.Base, file.Source, "--", path)
	}
	if scope == ScopeUncommitted && !file.isNew() {
		return gitVerbatim(root, "diff", "HEAD", "--", path)
	}
	if file.Base == "" || file.isNew() {
		return gitVerbatim(root, "diff", "--no-index", "/dev/null", path)
	}
	if isBlob(root, file.Base) {
		current := StoreFileBlob(root, path)
		if current == "" {
			return ""
		}
		return gitVerbatim(root, "diff", file.Base, current)
	}
	return gitVerbatim(root, "diff", file.Base, "--", path)
}

// BaseContent is the file as its diff starts from: the reviewed blob, the file in the base commit,
// or nothing for a new file.
func BaseContent(file *ScopedFile) string {
	if file.Base == "" || file.isNew() {
		return ""
	}
	if isBlob(file.Root, file.Base) {
		return gitVerbatim(file.Root, "cat-file", "blob", file.Base)
	}
	return gitVerbatim(file.Root, "show", file.Base+":"+file.Path)
}

var hunkOldRangePattern = regexp.MustCompile(`^@@ -(\d+)(?:,(\d+))? \+\d+(?:,\d+)? @@`)

// WithHunkApplied is content with only the hunkIndex-th hunk of diff, a diff from it, applied; ok
// is false if there is no such hunk.
func WithHunkApplied(content, diff string, hunkIndex int) (applied string, ok bool) {
	type hunk struct {
		oldStart, oldCount int
		rows               []string
	}
	var hunks []hunk
	for row := range strings.Lines(diff) {
		if found := hunkOldRangePattern.FindStringSubmatch(row); found != nil {
			oldStart, _ := strconv.Atoi(found[1])
			oldCount := 1
			if found[2] != "" {
				oldCount, _ = strconv.Atoi(found[2])
			}
			hunks = append(hunks, hunk{oldStart, oldCount, nil})
		} else if len(hunks) > 0 {
			hunks[len(hunks)-1].rows = append(hunks[len(hunks)-1].rows, row)
		}
	}
	if hunkIndex < 0 || hunkIndex >= len(hunks) {
		return "", false
	}
	chosen := hunks[hunkIndex]
	var newSide []string
	lastKind := ""
	for _, row := range chosen.rows {
		if strings.HasPrefix(row, `\`) {
			// "\ No newline at end of file" is about the line before it.
			if (lastKind == " " || lastKind == "+") && len(newSide) > 0 {
				newSide[len(newSide)-1] = strings.TrimSuffix(newSide[len(newSide)-1], "\n")
			}
			continue
		}
		lastKind = prefixRunes(row, 1)
		if lastKind == " " || lastKind == "+" {
			newSide = append(newSide, row[1:])
		}
	}
	lines := slices.Collect(strings.Lines(content))
	start := chosen.oldStart - 1
	if chosen.oldCount == 0 {
		start = chosen.oldStart
	}
	return strings.Join(slices.Concat(lines[:clampIndex(start, len(lines))], newSide, lines[clampIndex(start+chosen.oldCount, len(lines)):]), ""), true
}

// clampIndex is where a Python slice bound i falls in a list of n.
func clampIndex(i, n int) int {
	if i < 0 {
		i += n
	}
	return min(max(i, 0), n)
}

// CommitBlobs is the blob of every file the commit touched, as it was in that commit, for Ctrl+Y on
// a commit to mark them reviewed; a file the commit deleted is left out.
func CommitBlobs(root, commit string) map[FileKey]string {
	blobs := map[FileKey]string{}
	for _, path := range strings.Fields(Git(root, "diff-tree", "--root", "--no-commit-id", "--name-only", "-r", commit)) {
		if blob := strings.TrimSpace(Git(root, "rev-parse", "-q", "--verify", commit+":"+path)); blob != "" {
			blobs[FileKey{root, path}] = blob
		}
	}
	return blobs
}
