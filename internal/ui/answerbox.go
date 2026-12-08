package ui

import (
	"strconv"
	"strings"
	"unicode/utf8"

	"pitwall/internal/status"
)

// AnswerBox shows the options of the question an @N just typed names, in a box over the status.
// ↑/↓ choose one and Enter sends the line with it after the @N; typing on instead gives an answer
// of one's own. When the @N names an option, the box shows it chosen, typing on adds a comment to
// it, and ↑/↓ change the @N to another option's.
type AnswerBox struct {
	Question string
	Options  []string
	Choice   int
	// Where in the line, in runes, the @N naming the chosen option is, when one does.
	OptionReferenceSpan *[2]int
}

// BoxRow is a row of a box drawn over the body, its border included.
type BoxRow struct {
	Text string
	Attr Attr
}

func boxRows(title string, body []BoxRow, width int) []BoxRow {
	inner := width - 4
	title = "─ " + title + " "
	rows := []BoxRow{{"╭" + title + strings.Repeat("─", max(width-2-DisplayWidth(title), 0)) + "╮", Dim}}
	for _, row := range body {
		rows = append(rows, BoxRow{"│ " + leftJustify(row.Text, inner) + " │", row.Attr})
	}
	return append(rows, BoxRow{"╰" + strings.Repeat("─", max(width-2, 0)) + "╯", Dim})
}

func (b *AnswerBox) Rows(width int) []BoxRow {
	inner := width - 4
	var body []BoxRow
	for _, part := range Wrap(b.Question, inner, "") {
		body = append(body, BoxRow{part, Pair(WaitingColor) | Bold})
	}
	body = append(body, BoxRow{})
	for number, option := range b.Options {
		chosen := number == b.Choice
		mark, attr := " ", Pair(WaitingColor)
		if chosen {
			mark, attr = "❯", attr|Bold
		}
		for _, part := range Wrap(mark+" "+option, inner, "  ") {
			body = append(body, BoxRow{part, attr})
		}
	}
	hint := "  type an answer"
	if len(b.Options) > 0 {
		hint = "  or type an answer of your own"
		if b.OptionReferenceSpan != nil {
			hint = "  type on to add a comment"
		}
	}
	for _, part := range Wrap(hint, inner, "") {
		body = append(body, BoxRow{part, Dim})
	}
	return boxRows("Answers", body, width)
}

func optionsOf(questions []status.Question, text string) ([]string, bool) {
	for _, q := range questions {
		if q.Text == text {
			return q.Options, true
		}
	}
	return nil, false
}

// AnswerBoxAtCursor is the box of answers for the question an @N right before the cursor names;
// box itself while it still shows that question, so its choice stays. When the last @N before the
// cursor names an option, the box of its question with that option chosen.
func AnswerBoxAtCursor(line *InputLine, numberedItems []string, openQuestions []status.Question, box *AnswerBox) *AnswerBox {
	before := line.before()
	references := referencePattern.FindAllStringSubmatchIndex(before, -1)
	if len(references) == 0 {
		return nil
	}
	last := references[len(references)-1]
	number, _ := strconv.Atoi(before[last[2]:last[3]])
	item := ""
	if number > 0 && number <= len(numberedItems) {
		item = numberedItems[number-1]
	}
	if options, ok := optionsOf(openQuestions, item); ok && trailingReferencePattern.MatchString(before) {
		if box != nil && box.Question == item && box.OptionReferenceSpan == nil {
			return box
		}
		return &AnswerBox{Question: item, Options: options}
	}
	for _, q := range openQuestions {
		for choice, option := range q.Options {
			if item == q.Text+" › "+option {
				span := [2]int{utf8.RuneCountInString(before[:last[0]]), utf8.RuneCountInString(before[:last[1]])}
				return &AnswerBox{Question: q.Text, Options: q.Options, Choice: choice, OptionReferenceSpan: &span}
			}
		}
	}
	return nil
}

// MoveChoice moves the box's choice by direction; when the line names the chosen option, makes its @N name the new one.
func MoveChoice(line *InputLine, numberedItems []string, box *AnswerBox, direction int) {
	box.Choice = min(max(box.Choice+direction, 0), len(box.Options)-1)
	if box.OptionReferenceSpan == nil {
		return
	}
	start, end := box.OptionReferenceSpan[0], box.OptionReferenceSpan[1]
	reference := "@" + strconv.Itoa(indexOf(numberedItems, box.Question+" › "+box.Options[box.Choice])+1)
	runes := []rune(line.Draft)
	line.Draft = string(runes[:start]) + reference + string(runes[end:])
	if line.Cursor >= end {
		line.Cursor += utf8.RuneCountInString(reference) - (end - start)
	}
	box.OptionReferenceSpan = &[2]int{start, start + utf8.RuneCountInString(reference)}
	line.SaveDraft()
}

// CycleQuestionReference types @N of the first question at the cursor, or, when an @N of a question
// is right before it, turns that into @N of the next question in direction.
func CycleQuestionReference(line *InputLine, numberedItems []string, openQuestions []status.Question, direction int) {
	before, after := line.before(), line.after()
	reference := trailingReferencePattern.FindStringSubmatchIndex(before)
	current := ""
	if reference != nil {
		if number, _ := strconv.Atoi(before[reference[2]:reference[3]]); number > 0 && number <= len(numberedItems) {
			current = numberedItems[number-1]
		}
	}
	questionTexts := make([]string, len(openQuestions))
	for i, q := range openQuestions {
		questionTexts[i] = q.Text
	}
	var following string
	if at := indexOf(questionTexts, current); reference != nil && at >= 0 {
		following = questionTexts[((at+direction)%len(questionTexts)+len(questionTexts))%len(questionTexts)]
		before = before[:reference[0]]
	} else {
		following = questionTexts[0]
		if direction < 0 {
			following = questionTexts[len(questionTexts)-1]
		}
		if before != "" && !strings.HasSuffix(before, " ") {
			before += " "
		}
	}
	before += "@" + strconv.Itoa(indexOf(numberedItems, following)+1) + " "
	line.Set(before+after, utf8.RuneCountInString(before))
}

func indexOf(items []string, item string) int {
	for i, each := range items {
		if each == item {
			return i
		}
	}
	return -1
}
