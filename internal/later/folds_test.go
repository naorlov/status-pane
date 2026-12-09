package later

import (
	"maps"
	"os"
	"path/filepath"
	"testing"
)

func TestTheUnfoldedFileKeepsOnlyIdeasThatStillHaveAFile(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "2026-12-01-100000.md"), []byte("Kept\n"), 0o644)
	if err := WriteUnfoldedIdeas(dir, map[string]bool{"2026-12-01-100000.md": true, "2026-12-02-100000.md": true, "2026-12-03-100000.md": false}); err != nil {
		t.Fatal(err)
	}
	if got, want := ReadUnfoldedIdeas(dir), map[string]bool{"2026-12-01-100000.md": true}; !maps.Equal(got, want) {
		t.Fatalf("open ideas %v, want %v", got, want)
	}
	if files := IdeaFiles(dir); len(files) != 1 {
		t.Fatalf("the unfolded file reads as an idea: %v", files)
	}
}
