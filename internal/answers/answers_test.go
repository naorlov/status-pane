package answers

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func statusFileWithAnswers(t *testing.T, text string) string {
	statusFile := filepath.Join(t.TempDir(), "session.md")
	if err := os.WriteFile(File(statusFile), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return statusFile
}

func TestReadIgnoresHeadingsInCodeBlocksAndDocumentPutsNewestFirst(t *testing.T) {
	statusFile := statusFileWithAnswers(t, "## Why are the tests slow?\n\nThe disk.\n\n```\n## not a question\n```\n\n## Which tab?\n\nThe plan's.\n")
	got := Read(statusFile)
	want := []Answer{{"Why are the tests slow?", "The disk.\n\n```\n## not a question\n```"}, {"Which tab?", "The plan's."}}
	if !slices.Equal(got, want) {
		t.Fatalf("got %q", got)
	}
	if document := Document(got); document != "## Which tab?\n\nThe plan's.\n\n## Why are the tests slow?\n\nThe disk.\n\n```\n## not a question\n```\n" {
		t.Fatalf("document, newest first: %q", document)
	}
}

func TestNotDismissedNewestFirstSkipsDismissedUntilBroughtBack(t *testing.T) {
	statusFile := statusFileWithAnswers(t, "## One\n\na\n\n## Two\n\nb\n\n## Three\n\nc\n")
	all := Read(statusFile)
	SetDismissed(statusFile, "Three", true)
	SetDismissed(statusFile, "One", true)
	if got := NotDismissedNewestFirst(all, DismissedQuestions(statusFile)); !slices.Equal(got, []Answer{{"Two", "b"}}) {
		t.Fatalf("waiting: %q", got)
	}
	SetDismissed(statusFile, "Three", false)
	if got := NotDismissedNewestFirst(all, DismissedQuestions(statusFile)); !slices.Equal(got, []Answer{{"Three", "c"}, {"Two", "b"}}) {
		t.Fatalf("waiting, newest first: %q", got)
	}
}
