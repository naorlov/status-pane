package changes

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var (
	// CommitGraphRowPattern matches the characters of a commit graph's rows; a plan line starting with one keeps its indent.
	CommitGraphRowPattern  = regexp.MustCompile(`^[│├┤╯╰╮╭─◉○◆@×~]`)
	graphPattern           = regexp.MustCompile(`^[│├┤╯╰╮╭─◉○◆@×~ ]*`)
	graphCornersPattern    = regexp.MustCompile(`[╯╰╮╭─~]`)
	graphNodesPattern      = regexp.MustCompile(`[◉○◆@×├┤]`)
	gitGraphNodesPattern   = regexp.MustCompile(`[○◆@]`)
	notGraphLinePattern    = regexp.MustCompile(`[^│ ]`)
	gitToJJGraphCharacters = strings.NewReplacer("*", "○", "o", "◆", "|", "│", "/", "╯", `\`, "╮", "_", "─")
)

const jjGraphTemplate = `separate("\x1f", change_id.shortest(8).prefix(), change_id.shortest(8).rest(), commit_id.shortest(8).prefix(),` +
	` commit_id.shortest(8).rest(), author.name(), committer.timestamp().format("%H:%M"), commit_id) ++ "\n"` +
	` ++ if(description, description.first_line(), "(no description)") ++ "\n"`

// GraphContinuation is what a commit graph row's wrapped rows start with: its graph's lines carried
// down, without its nodes' marks and corners.
func GraphContinuation(source string) string {
	graph := graphPattern.FindString(source)
	return graphNodesPattern.ReplaceAllString(graphCornersPattern.ReplaceAllString(graph, " "), "│")
}

// GraphID is an id shown in a commit graph, with how many of its first characters tell it apart in
// the repo.
type GraphID struct {
	ID                 string
	UniquePrefixLength int
}

// GraphRow is a row of a commit graph: its graph characters, and for a commit's first row its ids
// and the rest.
type GraphRow struct {
	Graph  string
	Text   string
	Commit string
	IDs    []GraphID
}

// JJGraphRows is the commits from start to the working copy as jj log draws them; ok is false when
// jj can't.
func JJGraphRows(root, start string) (rows []GraphRow, ok bool) {
	output, exitCode, ok := run(root, "", 5*time.Second, "jj", "log", "--no-pager", "--color", "never", "--ignore-working-copy", "-r", start+"::@", "-T", jjGraphTemplate)
	if !ok || exitCode != 0 {
		return nil, false
	}
	for _, line := range splitLines(output, false) {
		graph := graphPattern.FindString(line)
		if !strings.Contains(line, "\x1f") {
			rows = append(rows, GraphRow{Graph: graph, Text: line[len(graph):]})
			continue
		}
		fields := strings.Split(line[len(graph):], "\x1f")
		if len(fields) != 7 {
			return nil, false
		}
		changeID, commitID := fields[0]+fields[1], fields[2]+fields[3]
		author, timeOfDay, commit := fields[4], fields[5], fields[6]
		rows = append(rows, GraphRow{graph, changeID + " " + commitID + "  " + author + " " + timeOfDay, commit, []GraphID{{changeID, runeCount(fields[0])}, {commitID, runeCount(fields[2])}}})
	}
	return rows, true
}

// GitGraphRows is the commits from start to HEAD as git log --graph draws them, in jj's characters.
func GitGraphRows(root, start string) []GraphRow {
	output := Git(root, "log", "--graph", "--boundary", "--abbrev=4", "--format=%x1f%h%x1f%H%x1f%an%x1f%ad%x1f%s", "--date=format:%H:%M", start+"..HEAD")
	head := strings.TrimSpace(Git(root, "rev-parse", "HEAD"))
	var rows []GraphRow
	for _, line := range splitLines(output, false) {
		graph, fields, _ := strings.Cut(line, "\x1f")
		graph = gitToJJGraphCharacters.Replace(graph)
		if fields == "" {
			rows = append(rows, GraphRow{Graph: graph})
			continue
		}
		parts := strings.SplitN(fields, "\x1f", 5)
		for len(parts) < 5 {
			parts = append(parts, "")
		}
		short, commit, author, timeOfDay, subject := parts[0], parts[1], parts[2], parts[3], parts[4]
		if commit == head {
			graph = strings.Replace(graph, "○", "@", 1)
		}
		if subject == "" {
			subject = "(no description)"
		}
		rows = append(rows,
			GraphRow{graph, shortHash(commit) + "  " + author + " " + timeOfDay, commit, []GraphID{{shortHash(commit), runeCount(short)}}},
			GraphRow{Graph: strings.NewReplacer("╯", " ", "╮", " ").Replace(gitGraphNodesPattern.ReplaceAllString(graph, "│")), Text: subject},
		)
	}
	return rows
}

func shortHash(commit string) string { return prefixRunes(commit, 8) }

// CommitGraph is the session's commits as a graph, as Markdown for the plan renderer.
type CommitGraph struct {
	Document
	// The rows that start a commit.
	CommitRows map[string]bool
	// How many of each id's first characters tell it apart in its repo, which are drawn bold.
	UniquePrefixLengths map[string]int
}

// CommitGraphDocument is the session's commits as a graph, from the commit before its first: each
// commit a row with its ids, author and time, then its description, then, once opened with →, its
// files. openedCommits holds the commits opened, by the 8 characters of their hash ChangeLine.Commit
// gives.
func CommitGraphDocument(repos []RepoChanges, starts map[string]string, openedCommits map[string]bool, shownPath func(string) string) CommitGraph {
	var text []string
	graph := CommitGraph{CommitRows: map[string]bool{}, UniquePrefixLengths: map[string]int{}}
	for _, repo := range repos {
		start := starts[repo.Root]
		if start == "" {
			continue
		}
		where := TildePath(repo.Root)
		heading := "# " + filepath.Base(repo.Root) + " · " + where
		text = append(text, heading, "")
		graph.Lines.Add(heading, heading, ChangeLine{Reference: "@repo " + where, Root: repo.Root})
		var rows []GraphRow
		if info, err := os.Stat(filepath.Join(repo.Root, ".jj")); err == nil && info.IsDir() {
			rows, _ = JJGraphRows(repo.Root, start)
		}
		if len(rows) == 0 {
			rows = GitGraphRows(repo.Root, start)
		}
		commit := ""
		for _, row := range rows {
			item := rightStrip(row.Graph + row.Text)
			text = append(text, item)
			if row.Commit != "" {
				commit = shortHash(row.Commit)
				graph.CommitRows[item] = true
				for _, id := range row.IDs {
					graph.UniquePrefixLengths[id.ID] = id.UniquePrefixLength
				}
				graph.Lines.Add(heading, item, ChangeLine{Reference: "@commit " + commit, Root: repo.Root, Commit: commit, CanOpen: true})
				continue
			}
			if row.Text == "" || commit == "" {
				continue
			}
			graph.Lines.Add(heading, item, ChangeLine{Reference: "@commit " + commit + ":message", Root: repo.Root, Commit: commit, CanOpen: true})
			if openedCommits[commit] {
				// The files under the description, as the graph's lines go on beside them.
				indent := notGraphLinePattern.ReplaceAllString(row.Graph, " ")
				for _, file := range numstatFiles(Git(repo.Root, "diff-tree", "--root", "--no-commit-id", "--numstat", "-r", commit)) {
					fileItem := indent + "  " + file.Path + " ·" + Glue + file.Counts()
					text = append(text, fileItem)
					graph.Lines.Add(heading, rightStrip(fileItem), ChangeLine{
						Reference: "@commit " + commit + " " + shownPath(filepath.Join(repo.Root, file.Path)), Root: repo.Root, Commit: commit, CanOpen: true, Path: file.Path,
					})
				}
			}
			commit = ""
		}
		text = append(text, "")
	}
	graph.Text = strings.Join(text, "\n")
	return graph
}
