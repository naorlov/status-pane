// Package later is the ideas put off for later, kept per repo under the state dir, one plain-text
// file per idea, which the Later tab edits as one bullet list.
package later

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	// Directory holds the ideas, under the state dir, one directory per repo.
	Directory = "later"
	// DroppedDirectory, under a repo's ideas, holds those /drop or emptying a bullet moved out of the list.
	DroppedDirectory = "dropped"
	// LegacyPlanDraftsDirectory is where /stash kept drafts before the Later tab, under Claude Code's project
	// directory; MoveLegacyPlanDrafts moves them into the Later list.
	LegacyPlanDraftsDirectory = "plan-drafts"
	// A stashed plan's folder holds these: the plan, the thoughts it was made from and its rounds of comments.
	StashedPlanFile     = "plan.md"
	StashedThoughtsFile = "thoughts.md"
)

var (
	headingMarksPattern = regexp.MustCompile(`^#+` + space + `+`)
	bulletPattern       = regexp.MustCompile(`^-(?: |$)`)
	repoRootByCwd       sync.Map
	// now names an idea's file by when it came in; tests set it.
	now = time.Now
)

// IdeasDir is where the ideas put off for later in cwd's repo are kept: under the state dir, named
// by the path of the repo's main worktree, so its worktrees share them, with each / as -, as Claude
// Code names its projects. Outside a repo, by cwd itself. "" while git can't say, as when it can't
// run or times out; a later call asks it again.
func IdeasDir(stateDir, cwd string) string {
	root, ok := repoRootByCwd.Load(cwd)
	if !ok {
		foundRoot, ok := repoRoot(cwd)
		if !ok {
			return ""
		}
		root, _ = repoRootByCwd.LoadOrStore(cwd, foundRoot)
	}
	return filepath.Join(stateDir, Directory, strings.ReplaceAll(root.(string), "/", "-"))
}

func repoRoot(cwd string) (root string, ok bool) {
	common, ok := git(cwd, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if !ok {
		return "", false
	}
	if common = strings.TrimSpace(common); strings.HasSuffix(common, "/.git") {
		return filepath.Dir(common), true
	}
	top, ok := git(cwd, "rev-parse", "--show-toplevel")
	if !ok {
		return "", false
	}
	if top = strings.TrimSpace(top); top != "" {
		return filepath.Clean(top), true
	}
	return filepath.Clean(cwd), true
}

// git is what git prints for args in root, empty when it fails; ok is false when it didn't
// run to its end: it couldn't start, or was stopped, as after 5 seconds.
func git(root string, args ...string) (output string, ok bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "git", append([]string{"-C", root}, args...)...).Output()
	var exitError *exec.ExitError
	return string(out), err == nil || errors.As(err, &exitError) && exitError.Exited()
}

// MoveLegacyPlanDrafts moves the drafts /stash kept in projectDir before the Later tab into the list, the
// oldest first, so the list keeps their order.
func MoveLegacyPlanDrafts(projectDir, ideasDir string) error {
	stash := filepath.Join(projectDir, LegacyPlanDraftsDirectory)
	type written struct {
		file string
		at   time.Time
	}
	var found []written
	for _, file := range IdeaFiles(stash) {
		if info, err := os.Stat(file); err == nil {
			found = append(found, written{file, info.ModTime()})
		}
	}
	slices.SortStableFunc(found, func(x, y written) int { return x.at.Compare(y.at) })
	for _, stashed := range found {
		if _, err := MoveToUnusedName(stashed.file, ideasDir, ""); err != nil {
			return err
		}
	}
	return nil
}

// IdeaFiles are the ideas, in the order they were added, which their names start with.
func IdeaFiles(ideasDir string) []string {
	entries, _ := os.ReadDir(ideasDir)
	var files []string
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".md") {
			files = append(files, filepath.Join(ideasDir, entry.Name()))
		}
	}
	return files
}

// mtimes are each idea file's name and when it was last written, to tell what another writer changed.
type mtimes map[string]int64

func ideaFileMtimes(ideasDir string) mtimes {
	listing := mtimes{}
	for _, file := range IdeaFiles(ideasDir) {
		if info, err := os.Stat(file); err == nil {
			listing[filepath.Base(file)] = info.ModTime().UnixNano()
		}
	}
	return listing
}

// MoveWithoutOverwriting moves source to destination unless something is there already, which a
// rename would replace; false when something is.
func MoveWithoutOverwriting(source, destination string) (bool, error) {
	if err := os.Link(source, destination); err != nil {
		if errors.Is(err, fs.ErrExist) {
			return false, nil
		}
		return false, err
	}
	return true, os.Remove(source)
}

// MoveToUnusedName moves file into ideasDir: under name if that is given and free, else named by the
// time, so the list keeps the order ideas came in. Never over a file already there, the agent's or
// the user's.
func MoveToUnusedName(file, ideasDir, name string) (string, error) {
	if err := os.MkdirAll(ideasDir, 0o755); err != nil {
		return "", err
	}
	stamp := now().Format("2006-01-02-150405")
	for n := 0; ; n++ {
		var destination string
		switch {
		case n == 0 && name == "":
			continue
		case n == 0:
			destination = filepath.Join(ideasDir, name)
		case n == 1:
			destination = filepath.Join(ideasDir, stamp+".md")
		default:
			destination = filepath.Join(ideasDir, fmt.Sprintf("%s-%d.md", stamp, n))
		}
		moved, err := MoveWithoutOverwriting(file, destination)
		if err != nil {
			return "", err
		}
		if moved {
			return destination, nil
		}
	}
}

// AddIdea writes a new idea in a file of its own, so it never replaces one the agent is writing.
func AddIdea(ideasDir, text string) (string, error) {
	if err := os.MkdirAll(ideasDir, 0o755); err != nil {
		return "", err
	}
	typed := filepath.Join(ideasDir, fmt.Sprintf(".typed-%d", os.Getpid()))
	if !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	if err := os.WriteFile(typed, []byte(text), 0o644); err != nil {
		return "", err
	}
	return MoveToUnusedName(typed, ideasDir, "")
}

// DropIdea moves an idea out of the list, into dropped/, where it can be taken back from; a stashed
// plan's folder goes with it.
func DropIdea(file string) error {
	if _, err := os.Stat(file); err != nil {
		return nil
	}
	dropped, err := MoveToUnusedName(file, filepath.Join(filepath.Dir(file), DroppedDirectory), filepath.Base(file))
	if err != nil {
		return err
	}
	if err := os.Rename(StashedPlanDir(file), StashedPlanDir(dropped)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// StashedPlanDir is the folder beside an idea that holds the plan /stash set aside as that idea.
func StashedPlanDir(ideaFile string) string {
	return strings.TrimSuffix(ideaFile, ".md") + ".plan"
}

// DraftIdeaNamePath is where the file beside a draft Ctrl+A made from an idea is kept: it holds the
// idea's name, so /discard or /stash puts it back under it.
func DraftIdeaNamePath(draft string) string {
	return draft + ".idea"
}

// IdeaEditorLines are an idea's file as the Later tab shows it: its first line as a bullet, without
// heading marks, and the rest indented under it.
func IdeaEditorLines(text string) []string {
	sources := splitLines(text)
	first := slices.IndexFunc(sources, func(source string) bool { return strip(source) != "" })
	if first < 0 {
		return nil
	}
	details := sources[first+1:]
	for len(details) > 0 && strip(details[len(details)-1]) == "" {
		details = details[:len(details)-1]
	}
	lines := []string{"- " + headingMarksPattern.ReplaceAllString(strip(sources[first]), "")}
	for _, source := range details {
		if strip(source) == "" {
			lines = append(lines, "")
		} else {
			lines = append(lines, "  "+source)
		}
	}
	return lines
}

// IdeaBlock is an idea in the Later tab's lines: a line at the margin with the lines under it that
// aren't, and the line it starts on.
type IdeaBlock struct {
	Start int
	Lines []string
}

func IdeaBlocks(lines []string) []IdeaBlock {
	var blocks []IdeaBlock
	for index, source := range lines {
		if strip(source) != "" && (!startsWithSpace(source) || len(blocks) == 0) {
			blocks = append(blocks, IdeaBlock{index, []string{source}})
		} else if len(blocks) > 0 {
			last := &blocks[len(blocks)-1]
			last.Lines = append(last.Lines, source)
		}
	}
	return blocks
}

func startsWithSpace(source string) bool {
	for _, r := range source {
		return isSpace(r)
	}
	return false
}

// IdeaText is an idea as its file holds it: plain lines, without the bullet and the indent the tab
// shows it with; empty for an empty bullet.
func IdeaText(block []string) string {
	title := bulletPattern.ReplaceAllString(strip(block[0]), "")
	var details []string
	for _, source := range block[1:] {
		if indented, ok := strings.CutPrefix(source, "  "); ok {
			details = append(details, indented)
		} else {
			details = append(details, lstrip(source))
		}
	}
	for len(details) > 0 && strip(details[len(details)-1]) == "" {
		details = details[:len(details)-1]
	}
	if title == "" && len(details) == 0 {
		return ""
	}
	return strings.Join(append([]string{title}, details...), "\n") + "\n"
}
