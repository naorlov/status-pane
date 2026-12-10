package ui

import (
	"fmt"
	"strings"

	"pitwall/internal/replies"
)

// ReplyCardRows are the newest reply not yet dismissed as a card width wide and at most height
// rows high, for the bottom of the Status tab: its question in the top border, with which of how
// many not dismissed it is, the reply drawn as a plan's lines, and the keys for it. A reply too long
// for the card is cut, and says the rest is in the Replies tab. The card is the agent's reply to the
// user; AnswerBox is the other way round, the options for the user's answer to the agent's question.
func ReplyCardRows(notDismissed []replies.Reply, width, height int) []BoxRow {
	reply := notDismissed[0]
	inner := width - 4
	title := reply.Question
	if len(notDismissed) > 1 {
		title += fmt.Sprintf(" · 1 of %d", len(notDismissed))
	}
	if titleRoom := width - 6; DisplayWidth(title) > titleRoom {
		runes := []rune(title)
		for len(runes) > 0 && DisplayWidth(string(runes))+1 > titleRoom {
			runes = runes[:len(runes)-1]
		}
		title = string(runes) + "…"
	}
	var content []BoxRow
	for _, row := range Wrapped(RenderPlan(reply.Text, nil, PlanRenderOptions{Selected: -1, Width: inner + 1}).Rows, inner+1, nil) {
		attr := row.Attr
		if len(row.Colours) > 0 {
			// The card draws a row in one attribute: code stays dim there, as without colours.
			attr |= Dim
		}
		content = append(content, BoxRow{strings.TrimRight(row.Text, " "), attr})
	}
	for len(content) > 0 && strings.TrimSpace(content[0].Text) == "" {
		content = content[1:]
	}
	for len(content) > 0 && strings.TrimSpace(content[len(content)-1].Text) == "" {
		content = content[:len(content)-1]
	}
	hint := dimRows("Ctrl+Y dismisses · Enter shows all replies", inner)
	// The borders and the hint take the rest of the rows.
	if room := max(height-2-len(hint), 1); len(content) > room {
		hint = dimRows("Ctrl+Y dismisses · Enter shows it in full", inner)
		room = max(height-2-len(hint), 1)
		rest := dimRows("… the rest in the Replies tab", inner)
		content = append(content[:max(room-len(rest), 0)], rest...)
	}
	return boxRows(title, append(content, hint...), width)
}

// dimRows are text wrapped to width, dimmed.
func dimRows(text string, width int) []BoxRow {
	var rows []BoxRow
	for _, part := range Wrap(text, width, "") {
		rows = append(rows, BoxRow{part, Dim})
	}
	return rows
}
