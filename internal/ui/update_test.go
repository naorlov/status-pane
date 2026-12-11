package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pitwall/internal/selfupdate"
	"pitwall/internal/state"
)

func TestTheFooterSaysWhatPitwallsCloneHasNew(t *testing.T) {
	p := newParallelTestPane(t)
	p.WriteSteps(2, "")
	p.Open()
	p.Resize(200, testHeight)
	p.model.update = updateState{clone: "/clone", headAtStart: "a"}
	p.send(updateCheckedMsg{selfupdate.UpstreamStatus{Head: "a", Behind: 3}, true})
	p.WaitFor(contains("/ more · pitwall: 3 new commits · /update"))
	p.send(updateCheckedMsg{selfupdate.UpstreamStatus{Head: "a", Behind: 1, Dirty: true}, true})
	if text := p.WaitFor(contains("pitwall: 1 new commit upstream")); strings.Contains(text, "· /update") {
		t.Error("a clone with changes of its own is offered a pull")
	}
	p.send(updateCheckedMsg{selfupdate.UpstreamStatus{Head: "b"}, true})
	p.WaitFor(contains("pitwall: clone has newer code · /update"))
	p.send(updateFailedMsg{"couldn't reach github.com"})
	p.WaitFor(contains("pitwall: update failed: couldn't reach github.com · "))
}

func TestACheckThatFailsKeepsWhatTheLastOneFound(t *testing.T) {
	p := newParallelTestPane(t)
	p.WriteSteps(2, "")
	p.Open()
	p.Resize(200, testHeight)
	p.model.update = updateState{clone: "/clone", headAtStart: "a"}
	p.send(updateCheckedMsg{selfupdate.UpstreamStatus{Head: "a", Behind: 2}, true})
	p.send(updateCheckedMsg{selfupdate.UpstreamStatus{}, false})
	p.WaitFor(contains("pitwall: 2 new commits · /update"))
}

// cloneBehindWithInstall makes a clone of pitwall one commit behind its upstream, whose install.sh
// runs script.
func cloneBehindWithInstall(t *testing.T, root, script string) string {
	t.Helper()
	upstream, other, clone := filepath.Join(root, "upstream.git"), filepath.Join(root, "other"), filepath.Join(root, "clone")
	git(t, root, "init", "-q", "--bare", upstream)
	git(t, root, "clone", "-q", upstream, other)
	git(t, other, "commit", "-q", "--allow-empty", "-m", "first")
	git(t, other, "push", "-q", "origin", "HEAD")
	git(t, root, "clone", "-q", upstream, clone)
	git(t, other, "commit", "-q", "--allow-empty", "-m", "second")
	git(t, other, "push", "-q", "origin", "HEAD")
	git(t, clone, "fetch", "-q")
	os.WriteFile(filepath.Join(clone, "install.sh"), []byte(script), 0o644)
	return clone
}

func TestUpdateShowsTheInstallFailureInTheFooter(t *testing.T) {
	p := newParallelTestPane(t)
	p.WriteSteps(2, "")
	p.Open()
	p.Resize(200, testHeight)
	clone := cloneBehindWithInstall(t, p.scratchDir, "echo \"couldn't pull: $PITWALL_CLONE_DIR\"\necho more\nexit 1\n")
	p.model.update = newUpdateState(clone)
	update := p.model.startUpdate()
	p.WaitFor(contains("pitwall: updating…"))
	p.send(update())
	p.WaitFor(contains("pitwall: update failed: couldn't pull: " + clone))
	if log := p.Read(state.SessionFile(p.StatusFile(), "update.log")); !strings.Contains(log, "more") {
		t.Errorf("update.log holds %q", log)
	}
}

func TestUpdateRestartsThePaneOnceTheCloneIsInstalled(t *testing.T) {
	p := newTestPaneInItsOwnHome(t)
	t.Setenv("XDG_RUNTIME_DIR", p.scratchDir)
	p.WriteSteps(2, "")
	p.Open()
	clone := cloneBehindWithInstall(t, p.scratchDir, "echo installed > \"$PITWALL_CLONE_DIR/installed\"\n")
	p.model.update = newUpdateState(clone)
	p.send(p.model.startUpdate()())
	if !state.Exists(filepath.Join(clone, "installed")) {
		t.Error("install.sh didn't run")
	}
	if !p.model.quitting || p.model.reloadStateJSON == "" {
		t.Error("the pane isn't restarting on the new code")
	}
}

func TestUpdateCheckOffInTheSettingsLooksForNothing(t *testing.T) {
	p := newTestPaneInItsOwnHome(t)
	p.Write(defaultSettingsPath(), `{"update_check": false}`)
	p.WriteSteps(2, "")
	p.Open()
	p.model.update = updateState{clone: "/clone"}
	if p.model.scheduleUpdateCheck(firstUpdateCheckDelay) != nil {
		t.Error("the pane looks for updates with update_check false")
	}
	p.model.setSplitView("Plan", true)
	if text := p.Read(defaultSettingsPath()); !strings.Contains(text, `"update_check":false`) {
		t.Errorf("saving another setting lost update_check: %s", text)
	}
}
