package changes

import (
	"os"
	"os/exec"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestTheSessionsCommitsAsAGraphFromTheCommitBeforeItsFirst(t *testing.T) {
	f := newFixture(t)
	repo, start, _ := sessionWithChanges(t, f, "Add the parser")
	head := repo.head()
	rows := GitGraphRows(repo.root, start)
	if len(rows) != 4 {
		t.Fatalf("rows = %+v", rows)
	}
	if rows[0].Graph != "@ " || rows[0].Commit != head || !strings.HasPrefix(rows[0].Text, head[:8]+"  t ") {
		t.Errorf("HEAD's row = %+v", rows[0])
	}
	if id := rows[0].IDs; len(id) != 1 || id[0].ID != head[:8] || id[0].UniquePrefixLength < 4 || id[0].UniquePrefixLength > 8 {
		t.Errorf("HEAD's ids = %+v", id)
	}
	if !reflect.DeepEqual(rows[1], GraphRow{Graph: "│ ", Text: "Add the parser"}) || rows[3].Text != "Before the session" {
		t.Errorf("description rows = %+v, %+v", rows[1], rows[3])
	}
	if rows[2].Graph != "◆ " || rows[2].Commit != start {
		t.Errorf("the boundary's row = %+v", rows[2])
	}

	session := NewSession("test", false, f.dirs)
	repos := session.Read(f.statusFile, time.Now())
	graph := CommitGraphDocument(repos, session.Snapshot().StartCommits, nil, session.ShownPath)
	heading := "# repo · ~/repo"
	pattern := regexp.MustCompile(`^# repo · ~/repo\n\n@ ` + head[:8] + `  t \d\d:\d\d\n│ Add the parser\n◆ ` + start[:8] + `  t \d\d:\d\d\n│ Before the session\n$`)
	if !pattern.MatchString(graph.Text) {
		t.Errorf("graph =\n%s", graph.Text)
	}
	commitRow := strings.Split(graph.Text, "\n")[2]
	if !graph.CommitRows[commitRow] || len(graph.CommitRows) != 2 || graph.UniquePrefixLengths[head[:8]] != rows[0].IDs[0].UniquePrefixLength {
		t.Errorf("commit rows = %v, prefixes = %v", graph.CommitRows, graph.UniquePrefixLengths)
	}
	if line := lineOf(t, graph.Lines, heading, heading, 0); line.Reference != "@repo ~/repo" || line.CanOpen {
		t.Errorf("the heading's line = %+v", line)
	}
	if line := lineOf(t, graph.Lines, heading, commitRow, 0); line != (ChangeLine{Reference: "@commit " + head[:8], Root: repo.root, Commit: head[:8], CanOpen: true}) {
		t.Errorf("the commit's line = %+v", line)
	}
	if line := lineOf(t, graph.Lines, heading, "│ Add the parser", 0); line.Reference != "@commit "+head[:8]+":message" || line.Commit != head[:8] {
		t.Errorf("the description's line = %+v", line)
	}

	// → opens a commit, listing its files under its description.
	opened := CommitGraphDocument(repos, session.Snapshot().StartCommits, map[string]bool{head[:8]: true}, session.ShownPath)
	fileItem := "│   parser.py ·" + Glue + "+1" + Glue + "−0"
	if !strings.Contains(opened.Text, "│ Add the parser\n"+fileItem+"\n◆ ") {
		t.Errorf("opened graph =\n%s", opened.Text)
	}
	if line := lineOf(t, opened.Lines, heading, fileItem, 0); line.Reference != "@commit "+head[:8]+" parser.py" || line.Path != "parser.py" || line.Commit != head[:8] {
		t.Errorf("the file's line = %+v", line)
	}

	if empty := CommitGraphDocument(repos, map[string]string{}, nil, session.ShownPath); empty.Text != "" {
		t.Errorf("without a start = %q", empty.Text)
	}
}

func TestAMergeIsDrawnInJJsCharacters(t *testing.T) {
	f := newFixture(t)
	repo := newRepo(t, f.home+"/repo", "main")
	repo.write("a.txt", "a\n")
	start := repo.commit("Base")
	repo.git("checkout", "-q", "-b", "side")
	repo.write("b.txt", "b\n")
	repo.commit("Side")
	repo.git("checkout", "-q", "main")
	repo.write("c.txt", "c\n")
	repo.commit("Main")
	repo.git("merge", "-q", "--no-edit", "side")
	var graphOnly []string
	for _, row := range GitGraphRows(repo.root, start) {
		if row.Text == "" {
			graphOnly = append(graphOnly, strings.TrimSpace(row.Graph))
		}
	}
	if strings.Join(graphOnly, " ") != "│╮ │╯" {
		t.Errorf("graph-only rows = %q", graphOnly)
	}
}

func TestGraphContinuationCarriesTheGraphsLinesDown(t *testing.T) {
	for source, want := range map[string]string{
		"│ ○  abc":    "│ │  ",
		"╭─╯ x":       "    ",
		"@  x":        "│  ",
		"~  (elided)": "   ",
		"├─╮ y":       "│   ",
		"plain":       "",
	} {
		if got := GraphContinuation(source); got != want {
			t.Errorf("GraphContinuation(%q) = %q, want %q", source, got, want)
		}
	}
	if !CommitGraphRowPattern.MatchString("│ x") || CommitGraphRowPattern.MatchString(" │ x") {
		t.Error("CommitGraphRowPattern")
	}
}

func TestAJJRepoIsDrawnAsJJLogDrawsIt(t *testing.T) {
	if _, err := exec.LookPath("jj"); err != nil {
		t.Skip("no jj")
	}
	f := newFixture(t)
	repo, start, _ := sessionWithChanges(t, f, "Add the parser")
	jj := func(env []string, args ...string) {
		t.Helper()
		cmd := exec.Command("jj", args...)
		cmd.Dir, cmd.Env = repo.root, append(os.Environ(), env...)
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("jj %v: %v\n%s", args, err, output)
		}
	}
	jj(nil, "git", "init", "--colocate")
	rows, ok := JJGraphRows(repo.root, start)
	if !ok || len(rows) < 6 {
		t.Fatalf("rows = %+v, %v", rows, ok)
	}
	working := rows[0]
	if working.Graph != "@  " || len(working.IDs) != 2 || len(working.IDs[0].ID) != 8 || working.IDs[1].ID != working.Commit[:8] {
		t.Errorf("the working copy's row = %+v", working)
	}
	if want := working.IDs[0].ID + " " + working.IDs[1].ID + "  t "; !strings.HasPrefix(working.Text, want) {
		t.Errorf("the working copy's text = %q, want it to start %q", working.Text, want)
	}
	if !reflect.DeepEqual(rows[1], GraphRow{Graph: "│  ", Text: "(no description)"}) || !reflect.DeepEqual(rows[3], GraphRow{Graph: "│  ", Text: "Add the parser"}) {
		t.Errorf("description rows = %+v, %+v", rows[1], rows[3])
	}
	session := NewSession("test", false, f.dirs)
	repos := session.Read(f.statusFile, time.Now())
	graph := CommitGraphDocument(repos, session.Snapshot().StartCommits, nil, session.ShownPath)
	if !strings.HasPrefix(graph.Text, "# repo · ~/repo\n\n@  "+working.IDs[0].ID+" ") {
		t.Errorf("graph =\n%s", graph.Text)
	}

	// A commit with no author name makes jj leave its field out, so the graph falls back to git's.
	jj([]string{"JJ_USER="}, "new", "--ignore-working-copy", "-m", "")
	if rows, ok := JJGraphRows(repo.root, start); ok {
		t.Errorf("rows with an author left out = %+v", rows)
	}
	graph = CommitGraphDocument(repos, session.Snapshot().StartCommits, nil, session.ShownPath)
	if !strings.Contains(graph.Text, "\n◆ "+start[:8]+"  t ") {
		t.Errorf("graph without jj =\n%s", graph.Text)
	}
}
