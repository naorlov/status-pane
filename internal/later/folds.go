package later

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// UnfoldedIdeasFile is where the list keeps the names of the ideas left open, one a line; the details of
// every other idea are folded.
func UnfoldedIdeasFile(ideasDir string) string { return filepath.Join(ideasDir, "unfolded") }

// ReadUnfoldedIdeas are the names of the ideas left open.
func ReadUnfoldedIdeas(ideasDir string) map[string]bool {
	open := map[string]bool{}
	text, _ := os.ReadFile(UnfoldedIdeasFile(ideasDir))
	for _, name := range strings.Split(string(text), "\n") {
		if name = strings.TrimSpace(name); name != "" {
			open[name] = true
		}
	}
	return open
}

// WriteUnfoldedIdeas writes the names of the ideas left open, leaving out those whose file is gone.
func WriteUnfoldedIdeas(ideasDir string, open map[string]bool) error {
	var names []string
	for name, isOpen := range open {
		if _, err := os.Stat(filepath.Join(ideasDir, name)); isOpen && err == nil {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	text := strings.Join(names, "\n")
	if text != "" {
		text += "\n"
	}
	return os.WriteFile(UnfoldedIdeasFile(ideasDir), []byte(text), 0o644)
}
