package hooks

import (
	"os"
	"path/filepath"
	"testing"

	"pitwall/internal/artifacts"
	"pitwall/internal/plans"
	"pitwall/internal/state"
)

func TestASessionOwnsThePlansAndArtifactsItWritesUnlessASessionStillRunningDoes(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	statusFile, err := state.CreateSessionFolder("zz-test-writer", t.TempDir(), "# Goal\n")
	if err != nil {
		t.Fatal(err)
	}
	plan := filepath.Join(plans.PlansDir(statusFile), "cache.md")
	artifact := filepath.Join(artifacts.Dir(statusFile), "merge.md")
	ended := filepath.Join(artifacts.Dir(statusFile), "ended.md")
	for _, file := range []string{plan, artifact, ended} {
		os.MkdirAll(filepath.Dir(file), 0o755)
		os.WriteFile(file, []byte("# Doc\n"), 0o644)
	}
	state.SetOwner(artifacts.OwnerFile(ended), "zz-test-ended")
	claimWrittenPlansAndArtifacts("zz-test-writer", statusFile, []string{plan, artifact, ended, "/elsewhere/notes.md"})
	for _, ownerFile := range []string{plans.OwnerFile(plan), artifacts.OwnerFile(artifact), artifacts.OwnerFile(ended)} {
		if owner := state.Owner(ownerFile); owner != "zz-test-writer" {
			t.Errorf("%s names %q", ownerFile, owner)
		}
	}
}
