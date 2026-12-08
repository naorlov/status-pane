package rounds

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCommentsAreHandedOverOneAtATimeTheNextOnceTheLastIsMarkedAnswered(t *testing.T) {
	now := time.Date(2026, 12, 9, 1, 17, 0, 0, time.UTC)
	var r Rounds
	r.Queue(`@3 ("Step one") shorter`, "Step one", nil, now)
	r.Queue(`@4 ("Step two") drop it`, "Step two", nil, now.Add(time.Second))
	next, changed := r.Advance("v1", nil, now)
	if next == nil || next.Number != 1 || !changed || *next.Start != "v1" {
		t.Fatalf("the first comment is handed over: %+v", next)
	}
	if next, _ := r.Advance("v2", nil, now); next != nil {
		t.Fatalf("nothing more is handed over before the first is answered: %+v", next)
	}
	next, _ = r.Advance("v2", map[int]bool{1: true}, now)
	if *r.Rounds[0].Result != "v2" || next == nil || next.Number != 2 || *next.Start != "v2" {
		t.Fatalf("answered, the first round ends where the second starts: %+v", r.Rounds)
	}
	if got := Request(*next); got != `@plan-comment 2: @4 ("Step two") drop it` {
		t.Fatalf("Request = %q", got)
	}
	if n, comment, ok := NumberOf(Request(*next)); !ok || n != 2 || comment != `@4 ("Step two") drop it` {
		t.Fatalf("NumberOf = %d %q %v", n, comment, ok)
	}
}

func TestRoundsAndAnsweredMarksAreReadFromTheirFiles(t *testing.T) {
	dir := t.TempDir()
	statusFile := filepath.Join(dir, "s.md")
	planFile := filepath.Join(dir, "s.plan")
	var r Rounds
	r.Queue("a", "A", nil, time.Now())
	if err := r.Write(planFile); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "s.plan.rounds.json")); err != nil {
		t.Fatal(err)
	}
	if got := Read(planFile); len(got.Rounds) != 1 || got.Rounds[0].Comment != "a" {
		t.Fatalf("Read = %+v", got)
	}
	if got := File(filepath.Join(dir, "s.plan.2.approved")); got != filepath.Join(dir, "s.plan.2.rounds.json") {
		t.Fatalf("a decided plan's rounds: %s", got)
	}
	os.WriteFile(AnsweredFile(statusFile), []byte("1\n#3\n\nnot a number\n"), 0o644)
	answered := Answered(statusFile)
	if !answered[1] || !answered[3] || len(answered) != 2 {
		t.Fatalf("Answered = %v", answered)
	}
	if round := (&Rounds{}).Queue("b", "B", answered, time.Now()); round.Number != 4 {
		t.Fatalf("a new plan's first comment is numbered %d, which a mark left for an earlier plan answers", round.Number)
	}
}
