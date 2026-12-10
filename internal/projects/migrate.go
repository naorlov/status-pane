package projects

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"pitwall/internal/agents"
	"pitwall/internal/later"
	"pitwall/internal/plans"
	"pitwall/internal/state"
)

// Migration is what Migrate did: the files in the state dir before and after, and those it wrote,
// such as each plan's and artifact's .owner; where each session and Later list went; and what it
// left where it was.
type Migration struct {
	FilesBefore, FilesAfter, FilesWritten int
	SessionsByProject                     map[string][]string
	LaterLists                            map[string]string
	Left                                  []string
	Moves                                 Moves
}

var (
	// A session's files before session folders: <id>.md and <id>.<anything>.
	sessionStatusName = regexp.MustCompile(`^([^.]+)\.md$`)
	sessionIDName     = regexp.MustCompile(`^((?:session_)?[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})\.`)
	// A plan decided before session folders: <id>.plan.<n>.<decision>, or the older <id>.plan.<decision>.
	legacyDecidedName = regexp.MustCompile(`^plan\.(?:(\d+)\.)?(approved|rejected)$`)
	legacySidecarName = regexp.MustCompile(`^plan\.(?:(\d+)\.)?(rounds\.json|thoughts|answered)$`)
)

// RunningPanesAndSessions are the pitwall panes, and the Claude Code and Kimi Code sessions, running now, which
// Migrate must not move files from under.
func RunningPanesAndSessions() []string {
	var running []string
	// pgrep misses some processes on macOS that ps lists.
	if out, err := exec.Command("ps", "-axo", "pid=,comm=").Output(); err == nil {
		for _, line := range strings.Split(string(out), "\n") {
			pid, command, _ := strings.Cut(strings.TrimSpace(line), " ")
			if filepath.Base(strings.TrimSpace(command)) == "pitwall" && pid != strconv.Itoa(os.Getpid()) {
				running = append(running, "a pitwall process, pid "+pid)
			}
		}
	}
	records, _ := filepath.Glob(filepath.Join(agents.ClaudeSessionsDir(), "*.json"))
	for _, record := range records {
		pid, err := strconv.Atoi(strings.TrimSuffix(filepath.Base(record), ".json"))
		if err == nil && pid > 0 && processRuns(pid) {
			running = append(running, "a Claude Code session, pid "+strconv.Itoa(pid))
		}
	}
	presences, _ := filepath.Glob(filepath.Join(agents.KimiDir(), "sessions", "*", "*", "presence", "*-*.json"))
	for _, presence := range presences {
		digits, _, _ := strings.Cut(filepath.Base(presence), "-")
		if pid, err := strconv.Atoi(digits); err == nil && processRuns(pid) {
			running = append(running, "a Kimi Code session, pid "+digits)
		}
	}
	return running
}

// Migrate moves the files of the state dir at stateDir, laid out as before session folders, into a
// folder per project: each session's into <project>/<id>/, without the id in their names, its plans
// and artifacts into the project's plans/ and artifacts/, owned by it, and each Later list into its
// project's later/. A session's project is that of the directory it started in, as its transcript
// says; one whose transcript is gone goes in unsorted/. Decided plans are numbered within their
// project, oldest first. Anything else is left where it is.
func Migrate(stateDir string) (Migration, error) {
	m := Migration{SessionsByProject: map[string][]string{}, LaterLists: map[string]string{}, Moves: Moves{}}
	m.FilesBefore = countFiles(stateDir)
	entries, err := os.ReadDir(stateDir)
	if err != nil {
		return m, err
	}
	ids := map[string]bool{}
	for _, entry := range entries {
		if match := sessionStatusName.FindStringSubmatch(entry.Name()); match != nil && entry.Type().IsRegular() {
			ids[match[1]] = true
		} else if match := sessionIDName.FindStringSubmatch(entry.Name()); match != nil {
			ids[match[1]] = true
		}
	}
	filesOf := map[string][]string{}
	for _, entry := range entries {
		name := entry.Name()
		if id, _, ok := strings.Cut(name, "."); ok && ids[id] {
			filesOf[id] = append(filesOf[id], name)
		} else if name != "settings.json" && name != later.Directory {
			m.Left = append(m.Left, name)
		}
	}
	var errs []error
	decided := map[string][]legacyDecided{}
	for _, id := range slices.Sorted(maps.Keys(filesOf)) {
		startDir := StartDirFromTranscript(id)
		project := state.UnsortedProject
		if startDir != "" {
			project = projectOfPath(stateDir, startDir)
		}
		m.SessionsByProject[project] = append(m.SessionsByProject[project], id)
		found, err := migrateSession(stateDir, id, filesOf[id], filepath.Join(stateDir, project), startDir, &m)
		errs = append(errs, err)
		decided[project] = append(decided[project], found...)
	}
	for project, plansDecided := range decided {
		errs = append(errs, numberDecidedPlans(filepath.Join(stateDir, project), plansDecided, &m))
	}
	errs = append(errs, migrateLaterLists(stateDir, &m))
	for project := range m.SessionsByProject {
		errs = append(errs, RewriteIdeas(filepath.Join(stateDir, project, later.Directory), withDefaultStateDir(stateDir, m.Moves)))
	}
	for _, project := range m.LaterLists {
		errs = append(errs, RewriteIdeas(filepath.Join(stateDir, project, later.Directory), withDefaultStateDir(stateDir, m.Moves)))
	}
	records, _ := filepath.Glob(filepath.Join(stateDir, "*", state.ProjectFile))
	m.FilesWritten += len(records)
	m.FilesAfter = countFiles(stateDir)
	return m, errors.Join(errs...)
}

// StartDirFromTranscript is the directory the session started in, as its transcript records it: the first cwd
// in Claude Code's, or Kimi Code's session's working directory; "" when neither is found.
func StartDirFromTranscript(id string) string {
	if agents.IsKimiSession(id) {
		return agents.ReadKimiSessionState(id).Cwd
	}
	transcripts, _ := filepath.Glob(filepath.Join(agents.ClaudeProjectsDir(), "*", id+".jsonl"))
	for _, transcript := range transcripts {
		file, err := os.Open(transcript)
		if err != nil {
			continue
		}
		scanner := bufio.NewScanner(file)
		scanner.Buffer(nil, 16<<20)
		for lines := 0; scanner.Scan() && lines < 200; lines++ {
			var record struct {
				Cwd string `json:"cwd"`
			}
			if json.Unmarshal(scanner.Bytes(), &record) == nil && record.Cwd != "" {
				file.Close()
				return record.Cwd
			}
		}
		file.Close()
	}
	return ""
}

// projectOfPath is the project of a directory: its repo's, as now, when it is still there; else
// named by its path, with the home of any machine as ~.
func projectOfPath(stateDir, dir string) string {
	local := state.LocalPath(state.TildePath(dir))
	if info, err := os.Stat(local); err == nil && info.IsDir() {
		if checkout, ok := state.FindCheckout(local); ok {
			if checkout.InRepo {
				state.RecordCheckout(state.ProjectDirIn(stateDir, checkout.ProjectName()), checkout)
			}
			return checkout.ProjectName()
		}
	}
	return state.ProjectNameOfPath(local)
}

// legacyDecided is a plan decided before session folders, with what was kept beside it, by suffix.
type legacyDecided struct {
	files    map[string]string
	name     string
	decision string
	owner    string
	at       time.Time
}

// migrateSession moves the session's files into its folder in projectDir, and its plans under
// review and artifacts into the project's; it gives its decided plans, to number with the project's.
func migrateSession(stateDir, id string, names []string, projectDir, startDir string, m *Migration) ([]legacyDecided, error) {
	folder := filepath.Join(projectDir, id)
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return nil, err
	}
	if startDir != "" {
		if err := os.WriteFile(filepath.Join(folder, state.StartDirFile), []byte(startDir+"\n"), 0o644); err == nil {
			m.FilesWritten++
		}
	}
	path := func(rest string) string { return filepath.Join(stateDir, id+"."+rest) }
	has := func(rest string) bool { return slices.Contains(names, id+"."+rest) }
	var errs []error
	own := func(ownerFile string) {
		if !exists(ownerFile) && os.WriteFile(ownerFile, []byte(id+"\n"), 0o644) == nil {
			m.FilesWritten++
		}
	}
	// By number; "" for those decided before plans were numbered, which share what is kept beside them.
	decidedByNumber := map[string][]*legacyDecided{}
	// The single plan under review of then, and what is kept beside it, or beside a plan decided
	// before plans were numbered, which share their names.
	unnumberedSidecarsFile := ""
	switch {
	case has("plan"):
		unnumberedSidecarsFile = "plan"
	case has("plan.approved"):
		unnumberedSidecarsFile = "plan.approved"
	case has("plan.rejected"):
		unnumberedSidecarsFile = "plan.rejected"
	}
	var taken []string
	for _, name := range names {
		rest := strings.TrimPrefix(name, id+".")
		if match := legacyDecidedName.FindStringSubmatch(rest); match != nil {
			info, _ := os.Stat(path(rest))
			d := &legacyDecided{files: map[string]string{".md": path(rest)}, name: plans.NameFor(plans.Title(path(rest))), decision: match[2], owner: id}
			if info != nil {
				d.at = info.ModTime()
			}
			decidedByNumber[match[1]] = append(decidedByNumber[match[1]], d)
			taken = append(taken, name)
		}
	}
	for _, name := range names {
		rest := strings.TrimPrefix(name, id+".")
		match := legacySidecarName.FindStringSubmatch(rest)
		if match == nil {
			continue
		}
		// Of two decided before plans were numbered, the one decided last wrote them.
		if decided := decidedByNumber[match[1]]; len(decided) > 0 && (match[1] != "" || unnumberedSidecarsFile != "plan") {
			slices.MaxFunc(decided, func(a, b *legacyDecided) int { return a.at.Compare(b.at) }).files["."+match[2]] = path(rest)
			taken = append(taken, name)
		}
	}
	if unnumberedSidecarsFile == "plan" {
		plansDir := filepath.Join(projectDir, "plans")
		newStem := freeName(projectDir, plans.NameFor(plans.Title(path("plan"))))
		errs = append(errs, moveFile(path("plan"), filepath.Join(plansDir, newStem+".md"), m.Moves))
		for _, suffix := range []string{".rounds.json", ".thoughts", ".answered"} {
			if has("plan" + suffix) {
				errs = append(errs, moveFile(path("plan"+suffix), filepath.Join(plansDir, newStem+suffix), m.Moves))
			}
		}
		own(filepath.Join(plansDir, newStem+".owner"))
		taken = append(taken, id+".plan", id+".plan.rounds.json", id+".plan.thoughts", id+".plan.answered")
	}
	for _, name := range names {
		rest := strings.TrimPrefix(name, id+".")
		switch {
		case slices.Contains(taken, name):
		case rest == "md":
			errs = append(errs, moveFile(path(rest), filepath.Join(folder, state.StatusFileName), m.Moves))
		case rest == "plans":
			errs = append(errs, migratePlansDir(path(rest), projectDir, own, m))
		case rest == "artifacts":
			errs = append(errs, migrateArtifactsDir(path(rest), projectDir, own, m))
		case rest == "plan.thoughts":
			// The thoughts of a plan the agent was still writing.
			destination := filepath.Join(projectDir, "plans", freeName(projectDir, "plan")+".thoughts")
			errs = append(errs, moveFile(path(rest), destination, m.Moves))
			own(strings.TrimSuffix(destination, ".thoughts") + ".owner")
		default:
			errs = append(errs, moveFile(path(rest), filepath.Join(folder, rest), m.Moves))
		}
	}
	var decided []legacyDecided
	for _, numbered := range decidedByNumber {
		for _, d := range numbered {
			decided = append(decided, *d)
		}
	}
	return decided, errors.Join(errs...)
}

// migratePlansDir moves a session's plans/ from before session folders into the project's.
func migratePlansDir(dir, projectDir string, own func(string), m *Migration) error {
	toDir := filepath.Join(projectDir, "plans")
	files, _ := filepath.Glob(filepath.Join(dir, "*.md"))
	var errs []error
	for _, file := range files {
		stem := strings.TrimSuffix(filepath.Base(file), ".md")
		newStem := freeName(projectDir, stem)
		errs = append(errs, moveDocument(dir, stem, toDir, newStem, toDir, m.Moves))
		own(filepath.Join(toDir, newStem+".owner"))
	}
	entries, _ := os.ReadDir(dir)
	for _, entry := range entries {
		stem, suffix, _ := strings.Cut(entry.Name(), ".")
		newStem := freeName(projectDir, stem)
		destination := filepath.Join(toDir, newStem+"."+suffix)
		errs = append(errs, moveFile(filepath.Join(dir, entry.Name()), destination, m.Moves))
		if suffix == "thoughts" {
			own(filepath.Join(toDir, newStem+".owner"))
		}
	}
	if errors.Join(errs...) == nil {
		os.Remove(dir)
	}
	return errors.Join(errs...)
}

// migrateArtifactsDir moves a session's artifacts/ from before session folders into the project's.
func migrateArtifactsDir(dir, projectDir string, own func(string), m *Migration) error {
	toDir := filepath.Join(projectDir, "artifacts")
	var errs []error
	for _, archive := range []string{"", "archive"} {
		files, _ := filepath.Glob(filepath.Join(dir, archive, "*.md"))
		for _, file := range files {
			stem := strings.TrimSuffix(filepath.Base(file), ".md")
			newStem := freeName(projectDir, stem)
			errs = append(errs, moveFile(file, filepath.Join(toDir, archive, newStem+".md"), m.Moves),
				moveDocument(dir, stem, toDir, newStem, "", m.Moves))
			own(filepath.Join(toDir, newStem+".owner"))
		}
	}
	errs = append(errs, moveRest(filepath.Join(dir, "archive"), filepath.Join(toDir, "archive"), m.Moves), moveRest(dir, toDir, m.Moves))
	return errors.Join(errs...)
}

// numberDecidedPlans moves the plans decided before session folders into the project's plans/,
// numbered after its last, oldest first.
func numberDecidedPlans(projectDir string, decided []legacyDecided, m *Migration) error {
	slices.SortStableFunc(decided, func(a, b legacyDecided) int { return a.at.Compare(b.at) })
	toDir := filepath.Join(projectDir, "plans")
	var errs []error
	for _, d := range decided {
		stem := fmt.Sprintf("%d-%s.%s", plans.LastDecidedNumber(toDir)+1, freeName(projectDir, d.name), d.decision)
		for _, suffix := range slices.Sorted(maps.Keys(d.files)) {
			errs = append(errs, moveFile(d.files[suffix], filepath.Join(toDir, stem+suffix), m.Moves))
		}
		if os.WriteFile(filepath.Join(toDir, stem+".owner"), []byte(d.owner+"\n"), 0o644) == nil {
			m.FilesWritten++
		}
	}
	return errors.Join(errs...)
}

// migrateLaterLists moves each later/<path with / as -> list into the later/ of the project of the
// path it names.
func migrateLaterLists(stateDir string, m *Migration) error {
	dir := filepath.Join(stateDir, later.Directory)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var errs []error
	for _, entry := range entries {
		if !entry.IsDir() {
			m.Left = append(m.Left, filepath.Join(later.Directory, entry.Name()))
			continue
		}
		project := projectOfPath(stateDir, undash(entry.Name()))
		m.LaterLists[entry.Name()] = project
		errs = append(errs, moveIdeas(filepath.Join(dir, entry.Name()), filepath.Join(stateDir, project, later.Directory), m.Moves))
	}
	if errors.Join(errs...) == nil {
		os.Remove(dir)
	}
	return errors.Join(errs...)
}

// undash is the path a name made of it with each / as - stands for: the one there is, where each
// - may be a / or a - of a name, else the home of any machine as ~ and the rest with - as /.
func undash(name string) string {
	parts := strings.Split(strings.TrimPrefix(name, "-"), "-")
	var walk func(dir string, rest []string) string
	walk = func(dir string, rest []string) string {
		if len(rest) == 0 {
			return dir
		}
		for n := len(rest); n >= 1; n-- {
			candidate := filepath.Join(dir, strings.Join(rest[:n], "-"))
			if info, err := os.Stat(candidate); err == nil && info.IsDir() {
				if found := walk(candidate, rest[n:]); found != "" {
					return found
				}
			}
		}
		return ""
	}
	if found := walk("/", parts); found != "" {
		return found
	}
	return "/" + strings.Join(parts, "/")
}

// withDefaultStateDir adds to moves each path as written under the usual state dir,
// ~/.local/state/pitwall, when the state dir is elsewhere, as for a copy of it.
func withDefaultStateDir(stateDir string, moves Moves) Moves {
	usual := filepath.Join(os.Getenv("HOME"), ".local", "state", "pitwall")
	if stateDir == usual {
		return moves
	}
	all := Moves{}
	for old, now := range moves {
		all[old] = now
		if relative, err := filepath.Rel(stateDir, old); err == nil {
			all[filepath.Join(usual, relative)] = now
		}
	}
	return all
}

// countFiles counts the files and links under dir.
func countFiles(dir string) int {
	count := 0
	filepath.WalkDir(dir, func(_ string, entry fs.DirEntry, err error) error {
		if err == nil && !entry.IsDir() {
			count++
		}
		return nil
	})
	return count
}

func processRuns(pid int) bool { return syscall.Kill(pid, 0) == nil }

// Summary says what Migrate did, a line each.
func (m Migration) Summary() string {
	var lines []string
	lines = append(lines, fmt.Sprintf("Files: %d before, %d after, %d of them written: start-dir, .owner and project.json files.", m.FilesBefore, m.FilesAfter, m.FilesWritten))
	if lost := m.FilesBefore + m.FilesWritten - m.FilesAfter; lost != 0 {
		lines = append(lines, fmt.Sprintf("%d files unaccounted for.", lost))
	}
	for _, project := range slices.Sorted(maps.Keys(m.SessionsByProject)) {
		lines = append(lines, fmt.Sprintf("%s: %d sessions", project, len(m.SessionsByProject[project])))
	}
	for _, old := range slices.Sorted(maps.Keys(m.LaterLists)) {
		lines = append(lines, fmt.Sprintf("later/%s → %s/later", old, m.LaterLists[old]))
	}
	if ids := m.SessionsByProject[state.UnsortedProject]; len(ids) > 0 {
		lines = append(lines, "Under unsorted/, their start dir not found: "+strings.Join(ids, ", "))
	}
	if len(m.Left) > 0 {
		lines = append(lines, "Left where they were: "+strings.Join(m.Left, ", "))
	}
	return strings.Join(lines, "\n") + "\n"
}
