package plans

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// State is what the list of plans marks a plan with, and the label before its name.
type State struct{ Mark, Label string }

// States are each plan's state, by its file's suffix: a plan under review is <session id>.plans/<name>.md,
// or the older single-plan file `<session id>.plan`.
var States = map[string]State{
	".plan":     {"●", "Under review"},
	".md":       {"●", "Under review"},
	".approved": {"✓", "Approved"},
	".rejected": {"✗", "Rejected"},
}

func StateOf(file string) (State, bool) {
	state, ok := States[suffix(file)]
	return state, ok
}

// SessionPlanFiles are the session's plans: those under review first, then those decided, the
// last decided first; deciding a plan touches its file.
func SessionPlanFiles(statusFile string) []string {
	decided := sessionFiles(statusFile, ".plan.", func(file string) bool {
		return suffix(file) == ".approved" || suffix(file) == ".rejected"
	})
	return append(PlansUnderReview(statusFile), decided...)
}

// PlansDir is where the session's plans under review are, each as <name>.md.
func PlansDir(statusFile string) string { return withSuffix(statusFile, ".plans") }

// PlansUnderReview are the session's plans under review: the older single-plan file
// `<session id>.plan` first, then those in PlansDir by name.
func PlansUnderReview(statusFile string) []string {
	var files []string
	if legacyPlan := withSuffix(statusFile, ".plan"); exists(legacyPlan) {
		files = append(files, legacyPlan)
	}
	named, _ := filepath.Glob(filepath.Join(PlansDir(statusFile), "*.md"))
	slices.Sort(named)
	return append(files, named...)
}

// PlansBeingWritten are the plans a draft was handed over for and the agent hasn't written yet: each
// as the plan file its thoughts are kept beside, the file not there yet.
func PlansBeingWritten(statusFile string) []string {
	var files []string
	if legacyPlan := withSuffix(statusFile, ".plan"); !exists(legacyPlan) && exists(ThoughtsFile(legacyPlan)) {
		files = append(files, legacyPlan)
	}
	thoughts, _ := filepath.Glob(filepath.Join(PlansDir(statusFile), "*.thoughts"))
	slices.Sort(thoughts)
	for _, file := range thoughts {
		if plan := withSuffix(file, ".md"); !exists(plan) {
			files = append(files, plan)
		}
	}
	return files
}

// FreePlanFileFor is a file in PlansDir for a plan titled title that no plan under review, nor any
// thoughts kept for one, has: its title's words in lowercase, joined by -, numbered when taken.
func FreePlanFileFor(statusFile, title string) string {
	words := strings.FieldsFunc(strings.ToLower(title), func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9')
	})
	name := cmp.Or(strings.Join(words, "-"), "plan")
	if len(name) > 40 {
		name = strings.TrimRight(name[:40], "-")
	}
	for n := 1; ; n++ {
		candidate := name
		if n > 1 {
			candidate = fmt.Sprintf("%s-%d", name, n)
		}
		file := filepath.Join(PlansDir(statusFile), candidate+".md")
		if !exists(file) && !exists(ThoughtsFile(file)) {
			return file
		}
	}
}

// Name is how requests name a plan under review: its file's name without .md, or "plan" for
// <session id>.plan.
func Name(plan string) string {
	if suffix(plan) == ".plan" {
		return "plan"
	}
	return strings.TrimSuffix(filepath.Base(plan), ".md")
}

// AnsweredFile is where the agent marks a comment on a plan under review answered: <name>.answered
// beside it, or <session id>.plan.answered; and where those marks are kept beside a decided plan.
func AnsweredFile(plan string) string {
	if s := suffix(plan); s == ".md" || s == ".approved" || s == ".rejected" {
		return withSuffix(plan, ".answered")
	}
	return plan + ".answered"
}

// DecidedPlanFile is where a plan under review goes once decided ("approved" or "rejected"):
// <session id>.plan.<n>.<decision> beside statusFile, numbered so that no decided plan replaces another.
func DecidedPlanFile(statusFile, decision string) string {
	for n := 1; ; n++ {
		if file := withSuffix(statusFile, fmt.Sprintf(".plan.%d.%s", n, decision)); !exists(file) {
			return file
		}
	}
}

// Title is a plan's first heading, or its file's name when it has none.
func Title(file string) string {
	text, err := os.ReadFile(file)
	if err != nil {
		return filepath.Base(file)
	}
	for _, source := range SplitLines(string(text)) {
		if heading := HeadingPattern.FindStringSubmatch(source); heading != nil {
			return strip(heading[2])
		}
	}
	return filepath.Base(file)
}

// OpenQuestionCount is how many unchecked `- [ ]` items are under the plan's Open questions heading.
func OpenQuestionCount(text string) int {
	count, inSection := 0, false
	for _, source := range SplitLines(text) {
		if heading := HeadingPattern.FindStringSubmatch(source); heading != nil {
			inSection = strings.ToLower(strip(heading[2])) == "open questions"
		} else if inSection && OpenQuestionPattern.MatchString(source) {
			count++
		}
	}
	return count
}

// ThoughtsFile is where the draft a plan was made from is kept: <name>.thoughts beside a plan under
// review, <session id>.plan.thoughts, or .plan.<n>.thoughts beside a decided plan.
func ThoughtsFile(plan string) string {
	if s := suffix(plan); s == ".approved" || s == ".rejected" || s == ".md" {
		return withSuffix(plan, ".thoughts")
	}
	return plan + ".thoughts"
}

// RoundsFile is where the rounds of comments on a plan are kept: <name>.rounds.json beside a plan
// under review, <session id>.plan.rounds.json, or .plan.<n>.rounds.json beside a decided plan.
func RoundsFile(plan string) string {
	if s := suffix(plan); s == ".approved" || s == ".rejected" || s == ".md" {
		return withSuffix(plan, ".rounds.json")
	}
	return plan + ".rounds.json"
}

// DraftTitle is a draft's first heading, else Draft <n>.
func DraftTitle(file string) string {
	title := ""
	if exists(file) {
		title = Title(file)
	}
	if title != "" && title != filepath.Base(file) {
		return title
	}
	return fmt.Sprintf("Draft %d", DraftNumber(file))
}

// DraftNumber is the number a draft's name ends with; 0 if it ends with none.
func DraftNumber(file string) int {
	name := filepath.Base(file)
	digits := name[len(strings.TrimRight(name, "0123456789")):]
	number, _ := strconv.Atoi(digits)
	return number
}

// SessionDraftFiles are the session's drafts, the last written first.
func SessionDraftFiles(statusFile string) []string {
	return sessionFiles(statusFile, ".plan.draft.", func(file string) bool {
		number := strings.TrimPrefix(suffix(file), ".")
		return number != "" && strings.Trim(number, "0123456789") == ""
	})
}

// LastDraftNumberFile is where the last number handed out to a draft in draft's directory is kept,
// so none is used twice.
func LastDraftNumberFile(draft string) string {
	name, _, _ := strings.Cut(filepath.Base(draft), ".plan.draft.")
	return filepath.Join(filepath.Dir(draft), name+".plan.draft.last")
}

// NextDraftFile is the next draft's file, pathForNumber of its number, past the last number counter
// handed out and any file there is.
func NextDraftFile(counter string, pathForNumber func(int) string) string {
	last := 0
	if text, err := os.ReadFile(counter); err == nil {
		if number, err := strconv.Atoi(cmp.Or(strip(string(text)), "0")); err == nil {
			last = number
		}
	}
	for n := last + 1; ; n++ {
		if file := pathForNumber(n); !exists(file) {
			return file
		}
	}
}

// NextSessionDraftFile is the session's next draft, <session id>.plan.draft.<n>.
func NextSessionDraftFile(statusFile string) string {
	return NextDraftFile(withSuffix(statusFile, ".plan.draft.last"), func(n int) string {
		return withSuffix(statusFile, fmt.Sprintf(".plan.draft.%d", n))
	})
}

// SaveDraft writes the draft's lines, or with none, deletes it; its first write also uses up its number.
func SaveDraft(draft string, lines []string) error {
	if !exists(draft) {
		if err := os.MkdirAll(filepath.Dir(draft), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(LastDraftNumberFile(draft), fmt.Appendf(nil, "%d\n", DraftNumber(draft)), 0o644); err != nil {
			return err
		}
	}
	if len(lines) > 0 {
		return os.WriteFile(draft, []byte(strings.Join(lines, "\n")+"\n"), 0o644)
	}
	if err := os.Remove(draft); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// sessionFiles are the files beside the status file named <session id><infix>..., that keep, the
// last written first.
func sessionFiles(statusFile, infix string, keep func(string) bool) []string {
	prefix := strings.TrimSuffix(filepath.Base(statusFile), suffix(statusFile)) + infix
	entries, _ := os.ReadDir(filepath.Dir(statusFile))
	type written struct {
		file string
		at   time.Time
	}
	var found []written
	for _, entry := range entries {
		file := filepath.Join(filepath.Dir(statusFile), entry.Name())
		if !strings.HasPrefix(entry.Name(), prefix) || !keep(file) {
			continue
		}
		if info, err := os.Stat(file); err == nil {
			found = append(found, written{file, info.ModTime()})
		}
	}
	slices.SortStableFunc(found, func(x, y written) int { return y.at.Compare(x.at) })
	files := make([]string, len(found))
	for i, f := range found {
		files[i] = f.file
	}
	return files
}

// suffix is a file's last extension as Python's Path.suffix has it: none for a name that starts
// with its only dot or ends with a dot.
func suffix(file string) string {
	name := filepath.Base(file)
	dot := strings.LastIndex(name, ".")
	if dot <= 0 || dot == len(name)-1 {
		return ""
	}
	return name[dot:]
}

func withSuffix(file, newSuffix string) string {
	return strings.TrimSuffix(file, suffix(file)) + newSuffix
}

func exists(file string) bool {
	_, err := os.Stat(file)
	return err == nil
}
