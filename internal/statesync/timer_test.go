package statesync

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

func TestTheTimerOnMacOSIsALaunchdAgentThatSyncsEveryTwoMinutes(t *testing.T) {
	home := t.TempDir()
	files := TimerFiles("darwin", home, "/Users/someone/pitwall & co/build/pitwall", map[string]string{"PATH": "/usr/bin:/bin", "XDG_STATE_HOME": "/tmp/state"})
	plist, ok := files[filepath.Join(home, "Library", "LaunchAgents", "pitwall.sync.plist")]
	if len(files) != 1 || !ok {
		t.Fatalf("files %v", files)
	}
	for _, want := range []string{"<string>/Users/someone/pitwall &amp; co/build/pitwall</string>\n\t\t<string>sync</string>", "<key>StartInterval</key>\n\t<integer>120</integer>",
		"<key>XDG_STATE_HOME</key>\n\t\t<string>/tmp/state</string>", filepath.Join(home, "Library", "Logs", "pitwall-sync.log")} {
		if !strings.Contains(plist, want) {
			t.Errorf("the agent lacks %q:\n%s", want, plist)
		}
	}
	if _, err := exec.LookPath("plutil"); err == nil {
		file := filepath.Join(home, "agent.plist")
		os.WriteFile(file, []byte(plist), 0o644)
		if output, err := exec.Command("plutil", "-lint", file).CombinedOutput(); err != nil {
			t.Errorf("plutil: %s", output)
		}
	}
}

func TestTheTimerElsewhereIsASystemdUserTimerThatSyncsEveryTwoMinutes(t *testing.T) {
	files := TimerFiles("linux", "/home/someone", "/home/someone/status-pane/build/pitwall", map[string]string{"PATH": "/usr/bin:/bin"})
	service := files["/home/someone/.config/systemd/user/pitwall-sync.service"]
	timer := files["/home/someone/.config/systemd/user/pitwall-sync.timer"]
	for _, want := range []string{"Type=oneshot", `ExecStart="/home/someone/status-pane/build/pitwall" sync`, `Environment="PATH=/usr/bin:/bin"`} {
		if !strings.Contains(service, want) {
			t.Errorf("the service lacks %q:\n%s", want, service)
		}
	}
	for _, want := range []string{"OnUnitActiveSec=120s", "WantedBy=timers.target"} {
		if !strings.Contains(timer, want) {
			t.Errorf("the timer lacks %q:\n%s", want, timer)
		}
	}
}

// TestStartingAndStoppingTheTimerAsksLaunchdOrSystemd runs with a launchctl or systemctl that only
// writes down what it is asked, so no timer is ever loaded.
func TestStartingAndStoppingTheTimerAsksLaunchdOrSystemd(t *testing.T) {
	home, bin := t.TempDir(), t.TempDir()
	asked := filepath.Join(bin, "asked")
	for _, tool := range []string{"launchctl", "systemctl"} {
		os.WriteFile(filepath.Join(bin, tool), []byte("#!/bin/sh\necho \""+tool+" $*\" >> "+asked+"\n"), 0o755)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	paths, err := StartTimer(home, "/opt/pitwall")
	if err != nil {
		t.Fatal(err)
	}
	if !TimerInstalled(home) || len(paths) == 0 {
		t.Fatalf("no timer files: %v", paths)
	}
	if err := StopTimer(home); err != nil {
		t.Fatal(err)
	}
	if TimerInstalled(home) {
		t.Error("the timer's files are still there")
	}
	text, _ := os.ReadFile(asked)
	want := "launchctl bootout gui/%d/pitwall.sync\nlaunchctl bootstrap gui/%d " + filepath.Join(home, "Library", "LaunchAgents", "pitwall.sync.plist") + "\nlaunchctl bootout gui/%d/pitwall.sync\n"
	want = strings.ReplaceAll(want, "%d", strconv.Itoa(os.Getuid()))
	if runtime.GOOS != "darwin" {
		want = "systemctl --user daemon-reload\nsystemctl --user enable --now pitwall-sync.timer\nsystemctl --user disable --now pitwall-sync.timer\nsystemctl --user daemon-reload\n"
	}
	if string(text) != want {
		t.Errorf("asked:\n%s\nwant:\n%s", text, want)
	}
}
