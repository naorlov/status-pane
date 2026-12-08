package ui

import (
	"slices"
	"testing"

	"pitwall/internal/answers"
)

func TestOnlyAnAnswerNewSinceTheLastReadIsNotified(t *testing.T) {
	current := []answers.Answer{{Question: "Why are the tests slow?"}, {Question: "Which tab?"}}
	if got := AnswerNotifications(nil, current, "questions", "Claude"); got != nil {
		t.Fatalf("notified on the first read: %q", got)
	}
	if got := AnswerNotifications(map[string]bool{"Why are the tests slow?": true}, current, "questions", "Claude"); !slices.Equal(got, []string{"Claude answered: Which tab?"}) {
		t.Fatalf("got %q", got)
	}
	if got := AnswerNotifications(map[string]bool{}, current, "off", "Claude"); got != nil {
		t.Fatalf("notified with notifications off: %q", got)
	}
}
