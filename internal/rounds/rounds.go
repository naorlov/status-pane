// Package rounds follows the comments on a plan under review, one round a comment: the pane hands
// them to the agent one at a time, in the order they were written, and keeps the plan's text when
// each was handed over and when the agent marked it answered, so every change belongs to one comment.
package rounds

import (
	"encoding/json"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"pitwall/internal/plans"
	"pitwall/internal/state"
)

// Round is one comment on the plan and what the agent changed for it. A round not yet handed over
// has no Start; one handed over and not yet answered has no Result.
type Round struct {
	Number int `json:"number"`
	// Comment is the request as the agent gets it, its @N followed by the block's text, without the number.
	Comment string `json:"comment"`
	// Block is the text of the block the comment is about, as the user saw it.
	Block      string    `json:"block"`
	Written    time.Time `json:"written"`
	Start      *string   `json:"start,omitempty"`
	HandedOver time.Time `json:"handedOver,omitzero"`
	Result     *string   `json:"result,omitempty"`
	Answered   time.Time `json:"answered,omitzero"`
}

func (r Round) Waiting() bool    { return r.Start == nil }
func (r Round) Answering() bool  { return r.Start != nil && r.Result == nil }
func (r Round) IsAnswered() bool { return r.Result != nil }

// Version is a text of the plan and when it was taken.
type Version struct {
	Text string    `json:"text"`
	Time time.Time `json:"time"`
}

// Rounds are a plan's rounds, oldest first, and the versions the Plan tab shows them against.
type Rounds struct {
	Rounds []Round `json:"rounds"`
	// Held is the version the user reads and comments on, held from their first comment until they
	// look at the changes; nil while the Plan tab follows the plan as it changes.
	Held *Version `json:"held,omitempty"`
	// MarksSince is the version the user read before they looked at the changes: the plan shown marks
	// the blocks changed since, until their next comment holds a new version.
	MarksSince *Version `json:"marksSince,omitempty"`
}

// File is where a plan's rounds are kept.
func File(planFile string) string { return plans.RoundsFile(planFile) }

// AnsweredFile is where the agent marks a plan comment answered, by adding its number on a line of its own.
func AnsweredFile(statusFile string) string { return state.WithSuffix(statusFile, ".plan.answered") }

// Read is the plan's rounds, none when it has no rounds file.
func Read(planFile string) Rounds {
	var found Rounds
	if data, err := os.ReadFile(File(planFile)); err == nil {
		json.Unmarshal(data, &found)
	}
	return found
}

// Write keeps the rounds beside the plan, replacing the file whole so a reader never sees half of it.
func (r Rounds) Write(planFile string) error {
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	file := File(planFile)
	if err := os.WriteFile(file+".writing", data, 0o644); err != nil {
		return err
	}
	return os.Rename(file+".writing", file)
}

// Answered are the numbers the agent has marked answered.
func Answered(statusFile string) map[int]bool {
	found := map[int]bool{}
	data, _ := os.ReadFile(AnsweredFile(statusFile))
	for _, line := range strings.Split(string(data), "\n") {
		if n, err := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "#"))); err == nil {
			found[n] = true
		}
	}
	return found
}

var requestPattern = regexp.MustCompile(`^@plan-comment (\d+): ?`)

// Request is the line the agent gets for a round: its number, then the comment.
func Request(round Round) string {
	return "@plan-comment " + strconv.Itoa(round.Number) + ": " + round.Comment
}

// NumberOf is the round number a request starts with, and the comment after it.
func NumberOf(request string) (int, string, bool) {
	match := requestPattern.FindStringSubmatchIndex(request)
	if match == nil {
		return 0, request, false
	}
	n, _ := strconv.Atoi(request[match[2]:match[3]])
	return n, request[match[1]:], true
}

// Queue adds a comment on the plan as the last round, to be handed over in its turn. The first
// comment on a version holds it: shown is the plan's text the user read and commented on. Its number
// is one no round has had in the session, earlier plans' included, so a mark left in the answered
// file never answers it.
func (r *Rounds) Queue(comment, block, shown string, answered map[int]bool, now time.Time) Round {
	number := 1
	for _, round := range r.Rounds {
		number = max(number, round.Number+1)
	}
	for n := range answered {
		number = max(number, n+1)
	}
	if r.Held == nil {
		r.Held, r.MarksSince = &Version{shown, now}, nil
	}
	round := Round{Number: number, Comment: comment, Block: block, Written: now}
	r.Rounds = append(r.Rounds, round)
	return round
}

// Advance takes the agent's answered marks: the round being answered gets the plan's text as its
// result once marked. Then, with no round being answered, the next one waiting starts from the
// plan's text and is returned, for the caller to hand over. changed says whether to write them.
func (r *Rounds) Advance(planText string, answered map[int]bool, now time.Time) (next *Round, changed bool) {
	for i := range r.Rounds {
		round := &r.Rounds[i]
		if round.Answering() && answered[round.Number] {
			text := planText
			round.Result, round.Answered, changed = &text, now, true
		}
	}
	for i := range r.Rounds {
		round := &r.Rounds[i]
		if round.Answering() {
			return nil, changed
		}
		if round.Waiting() {
			text := planText
			round.Start, round.HandedOver = &text, now
			return round, true
		}
	}
	return nil, changed
}

// Waiting are the rounds not yet handed over.
func (r Rounds) Waiting() []Round {
	var found []Round
	for _, round := range r.Rounds {
		if round.Waiting() {
			found = append(found, round)
		}
	}
	return found
}

// SinceRead are the rounds written on the version held, or on the one the marks are since: those
// the Plan tab's header counts.
func (r Rounds) SinceRead() []Round {
	read := r.Held
	if read == nil {
		read = r.MarksSince
	}
	if read == nil {
		return nil
	}
	var found []Round
	for _, round := range r.Rounds {
		if !round.Written.Before(read.Time) {
			found = append(found, round)
		}
	}
	return found
}

// LookAtChanges lets go of the version held: the plan shows as it is now, the blocks changed since
// the version read marked.
func (r *Rounds) LookAtChanges() {
	if r.Held != nil {
		r.MarksSince, r.Held = r.Held, nil
	}
}
