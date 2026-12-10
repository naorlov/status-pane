package ui

import (
	"cmp"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"pitwall/internal/plans"
	"pitwall/internal/rounds"
)

// queuePlanComment keeps a comment on a line of the plan under review, as the Plan tab shows it, as a
// round for the pane to hand over in its turn, and says whether it did. From the view of what each
// comment changed, the plan is the latest.
func (m *Model) queuePlanComment(sent string) bool {
	if m.tab == "Artifacts" {
		return m.queueArtifactComment(sent)
	}
	f := &m.frame
	var shown string
	switch {
	case m.planUnderReviewShown(f) && f.document != nil:
		shown = *f.document
	case m.tab == "Plan" && f.roundsShown && f.planUnderReview && f.shownPlanFile == f.planFile:
		text, err := os.ReadFile(f.planFile)
		if err != nil {
			return false
		}
		shown = string(text)
	default:
		return false
	}
	// Not a line removed, which the plan view shows too.
	line := commentedLine(sent, selectablePlanLines(shown))
	if line == "" {
		return false
	}
	r := rounds.Read(f.planFile)
	r.Queue(sent, line, shown, rounds.AnsweredNumbers(m.path), m.now())
	return r.Write(f.planFile) == nil
}

// commentedLine is the plan line the first @N of a request names that is one of items, by its full text.
func commentedLine(sent string, items []string) string {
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
	next, changed := r.Advance(string(text), rounds.AnsweredNumbers(m.path), m.now())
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
			planBefore := string(text)
			round.PlanBefore, round.HandedOver = &planBefore, now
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

// selectablePlanLines are the lines of a plan as the plan view selects them, which a comment names.
func selectablePlanLines(text string) []string {
	return RenderPlan(text, nil, PlanRenderOptions{}).SelectableLines
}

var (
	comparisonsMutex sync.Mutex
	comparisons      = map[[2]string]rounds.Comparison{}
)

// comparePlans finds the lines added, removed and changed from one version of a plan to another.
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
	comparisons[key] = rounds.CompareLines(selectablePlanLines(old), selectablePlanLines(new))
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

// toggleRounds shows what each comment on the plan shown changed in its place, or the plan again:
// when it is the plan under review, as it is now, the lines changed since the version last read marked.
func (m *Model) toggleRounds() {
	if m.roundsShownFor == "" {
		m.roundsShownFor = m.frame.shownPlanFile
	} else {
		if m.roundsShownFor == m.frame.planFile {
			m.showLatestVersion()
		}
		m.roundsShownFor = ""
	}
	m.selected, m.scroll, m.scrollToSelection = 0, 0, true
}

// readingOlderVersion is whether the Plan tab holds a version of the plan under review, while a line
// is typed, that the agent has changed since.
func (m *Model) readingOlderVersion(f *frame) bool {
	if !m.planUnderReviewShown(f) || m.planText == nil {
		return false
	}
	text, err := os.ReadFile(f.planFile)
	return err == nil && string(text) != *m.planText
}

// showLatestVersion shows the plan under review as it is now, even while a line is typed, the first
// line changed since the reviewed version selected.
func (m *Model) showLatestVersion() {
	f := &m.frame
	text, err := os.ReadFile(f.planFile)
	if err != nil {
		return
	}
	latest := string(text)
	m.planText = &latest
	if r := rounds.Read(f.planFile); r.Reviewed != nil {
		for _, change := range comparePlans(r.Reviewed.Text, latest).Changes {
			if change.Kind != rounds.Removed {
				m.pendingSelectedLine = change.New
				break
			}
		}
	}
}

// planChangesSinceReviewed are the lines of the plan under review, as the Plan tab shows it, changed since the version the user reviewed; nil before their first comment on it.
func (m *Model) planChangesSinceReviewed(f *frame) *rounds.Comparison {
	reviewed := f.planRounds.Reviewed
	if !m.planUnderReviewShown(f) || f.document == nil || reviewed == nil {
		return nil
	}
	changes := comparePlans(reviewed.Text, *f.document)
	return &changes
}

func countPhrase(count int, noun string) string {
	if count != 1 {
		noun += "s"
	}
	return strconv.Itoa(count) + " " + noun
}

// roundsHeaderParts are what the header of the plan under review says of the comments on it: what
// they changed that isn't reviewed yet, and whether a newer version waits for the line being typed.
func (m *Model) roundsHeaderParts(f *frame) []string {
	r := f.planRounds
	if !m.planUnderReviewShown(f) {
		return nil
	}
	var waiting []string
	if m.readingOlderVersion(f) {
		waiting = []string{"Changed while you typed: send or clear the line"}
	}
	changes := m.planChangesSinceReviewed(f)
	if changes == nil || len(changes.Changes) == 0 {
		return waiting
	}
	comments := r.RoundsSince(r.Reviewed.Time)
	parts := []string{"Your " + countPhrase(len(comments), "comment") + " changed " + countPhrase(len(changes.Changes), "line")}
	if changes.IsRewrite() {
		parts[0] = "Rewritten after your comment"
		if len(comments) != 1 {
			parts[0] += "s"
		}
	}
	if strings.HasPrefix(m.line.Draft, "/approve") && waiting == nil {
		parts = append(parts, "Enter approves this version")
	} else {
		parts = append(parts, "Ctrl+D shows what each comment changed")
	}
	return append(parts, waiting...)
}

// selectedPlanChange is the change of the line selected in the plan under review, if it is marked.
func (m *Model) selectedPlanChange() *rounds.LineChange {
	f := &m.frame
	if f.planChanges == nil || f.planChanges.IsRewrite() || !f.selecting || m.selected < 0 || m.selected >= len(f.plan.SelectableLines) {
		return nil
	}
	item, removed := f.plan.SelectableLines[m.selected], f.plan.RemovedLines[m.selected]
	for i, change := range f.planChanges.Changes {
		if removed && change.Kind == rounds.Removed && change.Old == item || !removed && change.Kind != rounds.Removed && change.New == item {
			return &f.planChanges.Changes[i]
		}
	}
	return nil
}

// changeToFold is the fold key of the change Shift+← folds on the line selected: a changed line's,
// or a removed line's run; "" on another line, or one whose change is folded already.
func (m *Model) changeToFold() string {
	change := m.selectedPlanChange()
	if change == nil || change.Kind == rounds.Added || m.foldedChanges[changeFoldKey(*change)] {
		return ""
	}
	return changeFoldKey(*change)
}

// selectedFoldedChangeKey is the fold key of the folded change on the line selected, if there is one.
func (m *Model) selectedFoldedChangeKey() string {
	f := &m.frame
	if after, ok := f.plan.FoldedRemovedRuns[m.selected]; ok && f.selecting {
		return changeFoldKey(rounds.LineChange{Kind: rounds.Removed, AfterLine: after})
	}
	if change := m.selectedPlanChange(); change != nil && m.foldedChanges[changeFoldKey(*change)] {
		return changeFoldKey(*change)
	}
	return ""
}

// foldChange folds the change on the line selected, which stays selected, on the folded run when
// it is a removed line's.
func (m *Model) foldChange(key string) {
	f := &m.frame
	m.foldedChanges[key] = true
	for m.selected > 0 && f.plan.RemovedLines[m.selected] && f.plan.RemovedLines[m.selected-1] {
		m.selected--
	}
	m.scrollToSelection = true
}

// setEveryChangeFolded folds every change in the plan under review, or opens them all when folded is false.
func (m *Model) setEveryChangeFolded(folded bool) {
	clear(m.foldedChanges)
	if changes := m.frame.planChanges; folded && changes != nil && !changes.IsRewrite() {
		for _, change := range changes.Changes {
			if change.Kind != rounds.Added {
				m.foldedChanges[changeFoldKey(change)] = true
			}
		}
	}
}

// reviewSelectedPlanLine takes the change of the line selected into the reviewed version, which
// drops its mark, and selects the next line marked, else the one before.
func (m *Model) reviewSelectedPlanLine() {
	f := &m.frame
	change := m.selectedPlanChange()
	r := rounds.Read(f.planFile)
	if change == nil || r.Reviewed == nil {
		return
	}
	r.Reviewed.Text = rounds.WithLineChangeApplied(r.Reviewed.Text, *f.document, *change)
	if left := comparePlans(r.Reviewed.Text, *f.document).Changes; len(left) == 0 {
		// The next comment's changes are counted afresh.
		r.Reviewed.Time = m.now()
	}
	if r.Write(f.planFile) != nil {
		return
	}
	changes := f.planChanges.Changes
	at := slices.IndexFunc(changes, func(c rounds.LineChange) bool { return c == *change })
	next := at + 1
	if next >= len(changes) {
		next = at - 1
	}
	if next >= 0 {
		m.pendingSelectedLine = cmp.Or(changes[next].New, changes[next].Old)
	}
}

// reviewAllPlanChanges makes the plan under review, as shown, the reviewed version: no line is marked.
func (m *Model) reviewAllPlanChanges() {
	f := &m.frame
	r := rounds.Read(f.planFile)
	if r.Reviewed == nil || f.document == nil {
		return
	}
	r.Reviewed = &rounds.PlanVersion{Text: *f.document, Time: m.now()}
	r.Write(f.planFile)
}
