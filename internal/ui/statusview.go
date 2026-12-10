package ui

import (
	"strconv"
	"strings"
	"time"

	"pitwall/internal/status"
)

// CommentDraftLabel stands in the rows for the comment being typed under the selected line.
const CommentDraftLabel = "\x00draft"

// RequestLine is a request drawn under the item it names.
type RequestLine struct {
	Text       string
	Attr       Attr
	MarginNote string
}

// Rows draws the request at the indent, a row for each of its lines, the later ones under its text.
func (r RequestLine) Rows(indent string) []Row {
	var rows []Row
	for i, line := range strings.Split(r.Text, "\n") {
		note := r.MarginNote
		if i > 0 {
			line, note = "  "+line, ""
		}
		rows = append(rows, Row{Text: indent + line, Attr: r.Attr, MarginNote: note})
	}
	return rows
}

// PickedOption is the option a request picked, drawn in place of its question's options, like the request.
type PickedOption struct {
	Option     string
	Mark       string
	Attr       Attr
	MarginNote string
}

type RenderedStatus struct {
	Rows []Row
	// What @1, @2… refer to, in screen order.
	NumberedItems []string
	// The fold each line's click opens or folds, by the line's text.
	FoldKeyByLine map[string]string
	// The keys of the lines that can be selected, in screen order: an item's text, or a fold line's FoldSelectionKey.
	Selectable []string
	// The same keys by the index of their row, for a click to select it.
	SelectableByLine map[int]string
}

type StatusRenderOptions struct {
	Width              int
	Numbered           bool
	RequestLinesByItem map[string][]RequestLine
	OpenedFolds        map[string]bool
	Durations          map[string]string
	PickedOptions      map[string]PickedOption
	Selected           string
	// What a subagent line's age is counted from.
	Now time.Time
}

func stepAttr(line status.Line) Attr {
	if line.Contradicted {
		return Pair(ContradictedColor) | Bold
	}
	switch line.State {
	case "x":
		return Dim
	case ">":
		return Pair(CurrentColor) | Bold
	case "~":
		return Pair(CurrentColor)
	}
	return 0
}

// RenderStatus is the status as rows with their attributes and labels, before wrapping. A question
// in PickedOptions shows only the option a request picked, underlined, with the request's mark,
// colour and margin note. The selected line is highlighted, and an item gets the comment
// placeholder under it.
func RenderStatus(s status.Status, options StatusRenderOptions) RenderedStatus {
	picked := map[string]string{}
	for question, option := range options.PickedOptions {
		picked[question] = option.Option
	}
	render := RenderedStatus{FoldKeyByLine: map[string]string{}, SelectableByLine: map[int]string{}}
	addItem := func(text string, attr Attr, item, marginNote string) {
		render.NumberedItems = append(render.NumberedItems, item)
		render.Selectable = append(render.Selectable, item)
		render.SelectableByLine[len(render.Rows)] = item
		if item == options.Selected {
			attr |= Reverse
		}
		label := ""
		if options.Numbered {
			label = "@" + strconv.Itoa(len(render.NumberedItems))
		}
		render.Rows = append(render.Rows, Row{Text: text, Attr: attr, Label: label, MarginNote: marginNote})
		// Three columns in, where an item's options or substeps would start.
		indent := strings.Repeat(" ", indentWidth(text)+3)
		for _, request := range options.RequestLinesByItem[item] {
			render.Rows = append(render.Rows, request.Rows(indent)...)
		}
		if item == options.Selected {
			render.Rows = append(render.Rows, Row{Label: CommentDraftLabel, MarginNote: indent})
		}
	}
	for _, line := range status.Layout(s, status.LayoutOptions{Width: options.Width, OpenedFolds: options.OpenedFolds, PickedOptions: picked}) {
		switch line.Kind {
		case status.Blank:
			render.Rows = append(render.Rows, Row{})
		case status.GoalLine:
			render.Rows = append(render.Rows, Row{Text: line.Text, Attr: Bold})
		case status.WaitingHeading:
			render.Rows = append(render.Rows, Row{Text: line.Text, Attr: Pair(WaitingColor) | Bold})
		case status.QuestionLine:
			addItem(line.Text, Pair(WaitingColor)|Bold, line.Item, "")
		case status.OptionLine:
			addItem(line.Text, Pair(WaitingColor), line.Item, "")
		case status.PickedOptionLine:
			question, _, _ := strings.Cut(line.Item, " › ")
			option := options.PickedOptions[question]
			addItem("   "+option.Mark+" "+option.Option, option.Attr|Underline, line.Item, option.MarginNote)
		case status.FoldLine:
			key := status.FoldSelectionKey(line.FoldKey)
			render.FoldKeyByLine[strings.TrimSpace(line.Text)] = line.FoldKey
			render.Selectable = append(render.Selectable, key)
			render.SelectableByLine[len(render.Rows)] = key
			attr := Dim
			if key == options.Selected {
				attr |= Reverse
			}
			render.Rows = append(render.Rows, Row{Text: line.Text, Attr: attr, MarginNote: line.MarginNote})
		case status.StepLine:
			if line.FoldKey != "" {
				render.FoldKeyByLine[strings.TrimSpace(line.Text)] = line.FoldKey
			}
			marginNote := options.Durations[line.Item]
			if line.MarginNote != "" {
				marginNote = line.MarginNote
			}
			addItem(line.Text, stepAttr(line), line.Item, marginNote)
		case status.SubagentLine:
			note := " · no file yet"
			if !line.SubagentFileMtime.IsZero() {
				note = " · wrote " + FormatAge(max(options.Now.Sub(line.SubagentFileMtime).Seconds(), 0)) + " ago"
			}
			render.Rows = append(render.Rows, Row{Text: line.Text + note, Attr: Dim})
		}
	}
	return render
}
