package later

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// OpenIdeasFile is where the list keeps the names of the ideas left open, one a line; the details of
// every other idea are folded.
func OpenIdeasFile(ideasDir string) string { return filepath.Join(ideasDir, "open") }

// ReadOpenIdeas are the names of the ideas left open.
func ReadOpenIdeas(ideasDir string) map[string]bool {
	open := map[string]bool{}
	text, _ := os.ReadFile(OpenIdeasFile(ideasDir))
	for _, name := range strings.Split(string(text), "\n") {
		if name = strings.TrimSpace(name); name != "" {
			open[name] = true
		}
	}
	return open
}

// WriteOpenIdeas writes the names of the ideas left open, leaving out those whose file is gone.
func WriteOpenIdeas(ideasDir string, open map[string]bool) error {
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
	return os.WriteFile(OpenIdeasFile(ideasDir), []byte(text), 0o644)
}
