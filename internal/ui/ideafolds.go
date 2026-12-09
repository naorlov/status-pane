package ui

import (
	"path/filepath"
	"strconv"
	"strings"

	"pitwall/internal/later"
)

// IdeaFolds is which of a Later list's ideas are open, their details shown: those its unfolded file
// names, and those given their first detail while the pane runs. Every other idea's details are folded.
type IdeaFolds struct {
	dir  string
	open map[string]bool
	// Whether each idea last looked at had details, by its file's name; nil before the first look,
	// whose ideas were all there before the pane.
	hadDetails map[string]bool
}

func newIdeaFolds(dir string) *IdeaFolds {
	return &IdeaFolds{dir: dir, open: later.ReadUnfoldedIdeas(dir)}
}

// isOpen is whether the idea in file shows its details; an idea with no file yet, being typed, does.
func (f *IdeaFolds) isOpen(file string) bool {
	return file == "" || f.open[filepath.Base(file)]
}

func (f *IdeaFolds) setOpen(file string, open bool) {
	if file == "" || f.isOpen(file) == open {
		return
	}
	f.open[filepath.Base(file)] = open
	later.WriteUnfoldedIdeas(f.dir, f.open)
}

// openIdeasGivenDetails opens each idea that has details now and had none, or wasn't there, at the last look.
func (f *IdeaFolds) openIdeasGivenDetails(e *MarkdownEditor) {
	first := f.hadDetails == nil
	looked := map[string]bool{}
	for _, block := range later.IdeaBlocks(e.Lines) {
		file := e.ideas.FileAt(e.Lines, block.Start)
		if file == "" {
			continue
		}
		hasDetails := detailsEnd(block) > block.Start+1
		if !first && hasDetails && !f.hadDetails[filepath.Base(file)] {
			f.setOpen(file, true)
		}
		looked[filepath.Base(file)] = hasDetails
	}
	f.hadDetails = looked
}

// detailsEnd is the line after an idea's last detail; the line after its first when it has none.
func detailsEnd(block later.IdeaBlock) int {
	end := block.Start + 1
	for i, source := range block.Lines[1:] {
		if strings.TrimSpace(source) != "" {
			end = block.Start + i + 2
		}
	}
	return end
}

// ideaAt is the idea that line is its first line or one of its details; false on a blank line
// after an idea's last detail, which belongs to none for folding.
func (e *MarkdownEditor) ideaAt(line int) (later.IdeaBlock, bool) {
	for _, block := range later.IdeaBlocks(e.Lines) {
		if block.Start <= line && line < detailsEnd(block) {
			return block, true
		}
	}
	return later.IdeaBlock{}, false
}

func (e *MarkdownEditor) isFolded(block later.IdeaBlock) bool {
	return e.folds != nil && detailsEnd(block) > block.Start+1 && !e.folds.isOpen(e.ideas.FileAt(e.Lines, block.Start))
}

// hiddenLines is, for each line, whether it is a detail of a folded idea.
func (e *MarkdownEditor) hiddenLines() []bool {
	hidden := make([]bool, len(e.Lines))
	if e.folds == nil {
		return hidden
	}
	for _, block := range later.IdeaBlocks(e.Lines) {
		if e.isFolded(block) {
			for line := block.Start + 1; line < detailsEnd(block); line++ {
				hidden[line] = true
			}
		}
	}
	return hidden
}

// foldMarks are the right margin's marks on the ideas with details: ▶ and how many lines are folded, or ▼.
func (e *MarkdownEditor) foldMarks() map[int]string {
	marks := map[int]string{}
	if e.folds == nil {
		return marks
	}
	for _, block := range later.IdeaBlocks(e.Lines) {
		switch folded := detailsEnd(block) - block.Start - 1; {
		case folded == 0:
		case e.isFolded(block):
			marks[block.Start] = "▶" + strconv.Itoa(folded)
		default:
			marks[block.Start] = "▼"
		}
	}
	return marks
}

// nextShownLine is the nearest line from line in step's direction that isn't folded away; -1 past the ends.
func (e *MarkdownEditor) nextShownLine(line, step int) int {
	hidden := e.hiddenLines()
	for line += step; 0 <= line && line < len(e.Lines); line += step {
		if !hidden[line] {
			return line
		}
	}
	return -1
}

// keepCaretShown moves the caret off a folded detail, to the end of its idea's first line.
func (e *MarkdownEditor) keepCaretShown() {
	if block, ok := e.ideaAt(e.CaretLine); ok && e.CaretLine > block.Start && e.isFolded(block) {
		e.CaretLine, e.CaretColumn = block.Start, runeCount(e.Lines[block.Start])
	}
}

// openFoldedIdeaAt opens the folded idea line is part of, true if there was one: an edit that would
// change one of its details opens it instead, for the next key to make.
func (e *MarkdownEditor) openFoldedIdeaAt(line int) bool {
	if line < 0 || line >= len(e.Lines) || !e.hiddenLines()[line] {
		return false
	}
	block, _ := e.ideaAt(line)
	e.folds.setOpen(e.ideas.FileAt(e.Lines, block.Start), true)
	return true
}

// openFoldedIdeaAbove opens the folded idea that line would become a detail of when indented, true if there was one.
func (e *MarkdownEditor) openFoldedIdeaAbove(line int) bool {
	for above := line - 1; above >= 0; above-- {
		if strings.TrimSpace(e.Lines[above]) != "" {
			return e.openFoldedIdeaAt(above)
		}
	}
	return false
}

// pressFoldKey handles Shift+← and Shift+→ on the caret's idea and Ctrl+O on all of them; false for another key.
func (e *MarkdownEditor) pressFoldKey(key Key) bool {
	switch {
	case e.folds == nil || !key.Is("shift+left", "shift+right", "ctrl+o"):
		return false
	case key.Is("ctrl+o"):
		blocks := later.IdeaBlocks(e.Lines)
		anyFolded := false
		for _, block := range blocks {
			anyFolded = anyFolded || e.isFolded(block)
		}
		for _, block := range blocks {
			if detailsEnd(block) > block.Start+1 {
				e.folds.setOpen(e.ideas.FileAt(e.Lines, block.Start), anyFolded)
			}
		}
	default:
		if block, ok := e.ideaAt(e.CaretLine); ok && detailsEnd(block) > block.Start+1 {
			e.folds.setOpen(e.ideas.FileAt(e.Lines, block.Start), key.Is("shift+right"))
		}
	}
	e.keepCaretShown()
	return true
}

// dropDetailsOfEmptiedFoldedIdea takes a folded idea's details out with its first line once that is
// emptied, so an emptied folded idea is dropped whole, details and all.
func (e *MarkdownEditor) dropDetailsOfEmptiedFoldedIdea() {
	if len(later.IdeaBlocks(e.Lines)) != e.ideas.Len() {
		// An edit that added or joined ideas emptied no folded one, and the files no longer line up with them.
		return
	}
	block, ok := e.ideaAt(e.CaretLine)
	if !ok || e.CaretLine != block.Start || !e.isFolded(block) || strings.TrimSpace(strings.TrimPrefix(e.Lines[block.Start], "- ")) != "" {
		return
	}
	e.Lines = append(e.Lines[:block.Start+1], e.Lines[detailsEnd(block):]...)
}
