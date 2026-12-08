package ui

import (
	"slices"
	"testing"

	"pitwall/internal/replies"
)

func TestOnlyAReplyNewSinceTheLastReadIsNotified(t *testing.T) {
	current := []replies.Reply{{Question: "Why are the tests slow?"}, {Question: "Which tab?"}}
	if got := ReplyNotifications(nil, current, "questions", "Claude"); got != nil {
		t.Fatalf("notified on the first read: %q", got)
	}
	if got := ReplyNotifications(map[string]bool{"Why are the tests slow?": true}, current, "questions", "Claude"); !slices.Equal(got, []string{"Claude replied to: Which tab?"}) {
		t.Fatalf("got %q", got)
	}
	if got := ReplyNotifications(map[string]bool{}, current, "off", "Claude"); got != nil {
		t.Fatalf("notified with notifications off: %q", got)
	}
}
