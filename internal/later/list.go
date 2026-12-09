package later

import (
	"errors"
	"io/fs"
	"maps"
	"os"
	"unicode/utf8"

	"pitwall/internal/difflib"
)

// List is the Later tab's ideas as the lines of one bullet list, each idea's details indented
// under it, while each stays a plain-text file of its own. An edit rewrites only its idea's file, a
// bullet gets a file once it has text, and an emptied or merged idea's file moves to dropped/; so
// an idea an agent adds while the tab is open is never overwritten, and shows as soon as it is
// written. The lines and the caret are the editor's; List maps them to the files.
type List struct {
	Dir string
	// Each bullet's file, in their order, and its text as last read or written; no file for a
	// bullet with no text yet.
	ideas []idea
	// The ideas' names and times as last read or written, to tell when another writer changed them.
	knownMtimes mtimes
	// The files this list made, which, emptied again, are deleted rather than kept in dropped/: a typo erased.
	created map[string]bool
}

type idea struct{ file, text string }

// Caret is a place in the lines, its column in characters.
type Caret struct{ Line, Column int }

func NewList(dir string) *List {
	return &List{Dir: dir, created: map[string]bool{}}
}

// Read reads the ideas as lines, with an empty line after them, where typing adds one. The caret
// goes on caretFile's idea, lineInIdea lines into it and at column, both kept within it; else, at
// the start of the empty line.
func (l *List) Read(caretFile string, lineInIdea, column int) ([]string, Caret) {
	l.knownMtimes = ideaFileMtimes(l.Dir)
	var lines []string
	l.ideas = nil
	caret := Caret{-1, 0}
	for _, file := range IdeaFiles(l.Dir) {
		text, err := os.ReadFile(file)
		if err != nil {
			continue
		}
		shown := IdeaEditorLines(string(text))
		if len(shown) == 0 {
			continue
		}
		if file == caretFile {
			caret.Line = len(lines) + min(lineInIdea, len(shown)-1)
		}
		lines = append(lines, shown...)
		l.ideas = append(l.ideas, idea{file, IdeaText(shown)})
	}
	lines = append(lines, "")
	if caret.Line < 0 {
		return lines, Caret{len(lines) - 1, 0}
	}
	caret.Column = min(column, utf8.RuneCountInString(lines[caret.Line]))
	return lines, caret
}

// ChangedByOthers is whether another writer added, moved or wrote an idea since the list last read
// or wrote them.
func (l *List) ChangedByOthers() bool {
	return !maps.Equal(ideaFileMtimes(l.Dir), l.knownMtimes)
}

// ReadIfChanged reads the ideas again if another writer changed them, keeping the caret on its
// idea; else it gives back the lines and the caret as they are.
func (l *List) ReadIfChanged(lines []string, caret Caret) ([]string, Caret) {
	if !l.ChangedByOthers() {
		return lines, caret
	}
	index := IdeaIndexAt(lines, caret.Line)
	if index < 0 {
		return l.Read("", caret.Line, caret.Column)
	}
	return l.Read(l.ideas[index].file, caret.Line-IdeaBlocks(lines)[index].Start, caret.Column)
}

// IdeaIndexAt is which idea the line is part of; -1 on a blank line, which is part of none.
func IdeaIndexAt(lines []string, line int) int {
	if strip(lines[line]) == "" {
		return -1
	}
	blocks := IdeaBlocks(lines)
	for i := len(blocks) - 1; i >= 0; i-- {
		if blocks[i].Start <= line {
			return i
		}
	}
	return -1
}

// FileAt is the file of the idea the line is part of; empty when it is part of none, or its idea has no file yet.
func (l *List) FileAt(lines []string, line int) string {
	if index := IdeaIndexAt(lines, line); index >= 0 {
		return l.ideas[index].file
	}
	return ""
}

// Len is how many ideas the lines held when the list last read or wrote them.
func (l *List) Len() int { return len(l.ideas) }

// Save writes the lines' ideas, each to its own file: the bullets matched to the ideas they were,
// so an edit goes to its own idea's file and no other.
func (l *List) Save(lines []string) error {
	blocks := IdeaBlocks(lines)
	texts := make([]string, len(blocks))
	for i, block := range blocks {
		texts[i] = IdeaText(block.Lines)
	}
	unchangedByOthers := !l.ChangedByOthers()
	oldTexts := make([]string, len(l.ideas))
	for i, idea := range l.ideas {
		oldTexts[i] = idea.text
	}
	var ideas []idea
	for _, code := range difflib.New(oldTexts, texts, false).OpCodes() {
		if code.Tag == "equal" {
			ideas = append(ideas, l.ideas[code.I1:code.I2]...)
			continue
		}
		oldIdeas := l.ideas[code.I1:code.I2]
		for k, text := range texts[code.J1:code.J2] {
			file := ""
			if k < len(oldIdeas) {
				file = oldIdeas[k].file
			}
			switch {
			case text == "" && file != "":
				if err := l.deleteOrDrop(file); err != nil {
					return err
				}
				file = ""
			case file != "":
				if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
					return err
				}
			case text != "":
				added, err := AddIdea(l.Dir, text)
				if err != nil {
					return err
				}
				file = added
				l.created[file] = true
			}
			ideas = append(ideas, idea{file, text})
		}
		for _, leftover := range oldIdeas[min(code.J2-code.J1, len(oldIdeas)):] {
			if leftover.file != "" {
				if err := l.deleteOrDrop(leftover.file); err != nil {
					return err
				}
			}
		}
	}
	l.ideas = ideas
	// What another writer changed meanwhile is read in at the next look.
	if unchangedByOthers {
		l.knownMtimes = ideaFileMtimes(l.Dir)
	}
	return nil
}

func (l *List) deleteOrDrop(file string) error {
	if l.created[file] {
		delete(l.created, file)
		if err := os.Remove(file); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	}
	return DropIdea(file)
}
