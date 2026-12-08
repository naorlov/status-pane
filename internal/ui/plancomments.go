package ui

import (
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"pitwall/internal/plans"
	"pitwall/internal/rounds"
)

// queuePlanComment keeps a comment on the plan under review, as the Plan tab shows it, as a round for
// the pane to hand over in its turn, and says whether it did.
func (m *Model) queuePlanComment(sent string) bool {
	f := &m.frame
	if !m.planUnderReviewShown(f) || f.document == nil {
		return false
	}
	block := commentedBlock(sent, f.plan.SelectableLines)
	if block == "" {
		return false
	}
	r := rounds.Read(f.planFile)
	r.Queue(sent, block, *f.document, rounds.Answered(m.path), m.now())
	return r.Write(f.planFile) == nil
}

// commentedBlock is the plan line the first @N of a request names that is one of items, by its full text.
func commentedBlock(sent string, items []string) string {
	for _, match := range expandedReferencePattern.FindAllStringSubmatch(sent, -1) {
		for _, item := range items {
			if match[2] == item || match[2] == plans.ShortQuote(item) {
				return item
			}
		}
	}
	return ""
}

// handOverPlanComments hands the agent the next comment on the plan under review once it has marked
// the last one answered, keeping the plan's text at each, and gives the plan's rounds.
func (m *Model) handOverPlanComments(planFile string) rounds.Rounds {
	r := rounds.Read(planFile)
	if len(r.Rounds) == 0 {
		return r
	}
	text, err := os.ReadFile(planFile)
	if err != nil {
		return r
	}
	next, changed := r.Advance(string(text), rounds.Answered(m.path), m.now())
	if changed && r.Write(planFile) == nil && next != nil {
		appendLine(m.line.Inbox, rounds.Request(*next))
	}
	return r
}

// handOverWaitingPlanComments hands the agent, at once, the comments on the plan under review it
// hasn't had yet: it is being decided, after which none is handed over.
func (m *Model) handOverWaitingPlanComments(planFile string) {
	r := rounds.Read(planFile)
	text, err := os.ReadFile(planFile)
	if len(r.Waiting()) == 0 || err != nil {
		return
	}
	now := m.now()
	for i := range r.Rounds {
		if round := &r.Rounds[i]; round.Waiting() {
			start := string(text)
			round.Start, round.HandedOver = &start, now
			appendLine(m.line.Inbox, rounds.Request(*round))
		}
	}
	r.Write(planFile)
}

// movePlan moves the plan under review to where a decided plan is kept, with its rounds, and touches
// it, as the newest decided.
func movePlan(planFile, decided string) {
	os.Rename(planFile, decided)
	now := time.Now()
	os.Chtimes(decided, now, now)
	os.Rename(plans.RoundsFile(planFile), plans.RoundsFile(decided))
}

// planBlocks are a plan's blocks: the lines the plan view selects, which a comment names.
func planBlocks(text string) []string {
	return RenderPlan(text, nil, PlanRenderOptions{}).SelectableLines
}

var (
	comparisonsMutex sync.Mutex
	comparisons      = map[[2]string]rounds.Comparison{}
)

// comparePlans finds the blocks added, removed and changed from one version of a plan to another.
// Each frame compares the same versions again, so the last comparisons are kept.
func comparePlans(old, new string) rounds.Comparison {
	comparisonsMutex.Lock()
	defer comparisonsMutex.Unlock()
	key := [2]string{old, new}
	if found, ok := comparisons[key]; ok {
		return found
	}
	if len(comparisons) > 100 {
		clear(comparisons)
	}
	comparisons[key] = rounds.Compare(planBlocks(old), planBlocks(new))
	return comparisons[key]
}

// planUnderReviewShown is whether the Plan tab shows the plan under review itself, rather than a
// draft, its thoughts, its rounds or a decided plan.
func (m *Model) planUnderReviewShown(f *frame) bool {
	return m.tab == "Plan" && f.planUnderReview && f.shownTextFile == f.planFile && !f.roundsShown
}

// readShownPlanRounds reads the comments on the plan the Plan tab shows, and lets go of its rounds
// view once that plan isn't shown.
func (m *Model) readShownPlanRounds(f *frame, planFiles []string) {
	switch {
	case m.tab != "Plan" || m.thoughtsShownFor != "":
	case f.planUnderReview && f.shownPlanFile == f.planFile:
		f.shownPlanRounds = f.planRounds
	case slices.Contains(planFiles, f.shownPlanFile):
		f.shownPlanRounds = rounds.Read(f.shownPlanFile)
	}
	if m.roundsShownFor != f.shownPlanFile || len(f.shownPlanRounds.Rounds) == 0 {
		m.roundsShownFor = ""
	}
	f.roundsShown = m.roundsShownFor != ""
}

// toggleRounds shows the rounds of the plan shown in its place, or the plan again: when it is the
// plan under review, as it is now, the blocks changed since the version read marked.
func (m *Model) toggleRounds() {
	if m.roundsShownFor == "" {
		m.roundsShownFor = m.frame.shownPlanFile
	} else {
		if m.roundsShownFor == m.frame.planFile {
			m.lookAtChanges()
		}
		m.roundsShownFor = ""
	}
	m.selected, m.scroll, m.scrollToSelection = 0, 0, true
}

// readingOlderVersion is whether the Plan tab holds a version of the plan under review that the
// agent has changed since.
func (m *Model) readingOlderVersion() bool {
	f := &m.frame
	if !m.planUnderReviewShown(f) || f.planRounds.Held == nil {
		return false
	}
	text, err := os.ReadFile(f.planFile)
	return err == nil && string(text) != f.planRounds.Held.Text
}

// lookAtChanges lets go of the version of the plan under review held: the Plan tab shows the plan
// as it is now, every block changed since the version read marked, the first of them selected.
func (m *Model) lookAtChanges() {
	f := &m.frame
	r := rounds.Read(f.planFile)
	if r.Held == nil {
		return
	}
	if text, err := os.ReadFile(f.planFile); err == nil {
		for _, change := range comparePlans(r.Held.Text, string(text)).Changes {
			if change.Kind != rounds.Removed {
				m.pendingSelectedLine = change.New
				break
			}
		}
	}
	r.LookAtChanges()
	r.Write(f.planFile)
}

// planChangesSinceRead are the blocks of the plan under review changed since the version the user
// read, once they have looked at the changes; nil while a version is held, or none was.
func (m *Model) planChangesSinceRead(f *frame) *rounds.Comparison {
	since := f.planRounds.MarksSince
	if !m.planUnderReviewShown(f) || f.document == nil || since == nil || f.planRounds.Held != nil {
		return nil
	}
	changes := comparePlans(since.Text, *f.document)
	return &changes
}

func countPhrase(count int, noun string) string {
	if count != 1 {
		noun += "s"
	}
	return strconv.Itoa(count) + " " + noun
}

// roundsHeaderParts are what the header of the plan under review says of the comments on it: the
// version read and how many of the comments on it are answered; or, once the changes are looked at,
// what the comments changed.
func (m *Model) roundsHeaderParts(f *frame) []string {
	r := f.planRounds
	if !m.planUnderReviewShown(f) {
		return nil
	}
	comments := r.SinceRead()
	if r.Held != nil {
		answered := 0
		for _, round := range comments {
			if round.IsAnswered() {
				answered++
			}
		}
		return []string{
			"Reading the version of " + r.Held.Time.Local().Format("15:04"),
			strconv.Itoa(answered) + " of " + countPhrase(len(comments), "comment") + " answered",
			"Ctrl+D shows the changes",
		}
	}
	changes := m.planChangesSinceRead(f)
	if changes == nil {
		return nil
	}
	parts := []string{"Your " + countPhrase(len(comments), "comment") + " changed " + countPhrase(len(changes.Changes), "block")}
	if changes.Rewrite() {
		parts[0] = "Rewritten after your comment"
		if len(comments) != 1 {
			parts[0] += "s"
		}
	}
	if strings.HasPrefix(m.line.Draft, "/approve") {
		parts = append(parts, "Enter approves this version")
	} else {
		parts = append(parts, "Ctrl+D shows the rounds")
	}
	return parts
}
