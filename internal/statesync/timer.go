package statesync

import (
	"bytes"
	"cmp"
	"encoding/xml"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
)

const (
	// timerLabel names the launchd agent on macOS.
	timerLabel = "pitwall.sync"
	// timerUnit names the systemd user service and timer elsewhere.
	timerUnit = "pitwall-sync"
	// timerInterval is how often the timer syncs, in seconds.
	timerInterval = 120
)

// TimerFiles are the files that run `binary sync` every two minutes on goos, by their path under
// home: a launchd agent on macOS, a systemd user service and its timer elsewhere. The sync runs with
// env, such as the PATH to find git on and XDG_STATE_HOME.
func TimerFiles(goos, home, binary string, env map[string]string) map[string]string {
	names := slices.Sorted(maps.Keys(env))
	if goos == "darwin" {
		var variables strings.Builder
		for _, name := range names {
			fmt.Fprintf(&variables, "\t\t<key>%s</key>\n\t\t<string>%s</string>\n", escapeXML(name), escapeXML(env[name]))
		}
		plist := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>%s</string>
	<key>ProgramArguments</key>
	<array>
		<string>%s</string>
		<string>sync</string>
	</array>
	<key>StartInterval</key>
	<integer>%d</integer>
	<key>RunAtLoad</key>
	<true/>
	<key>ProcessType</key>
	<string>Background</string>
	<key>EnvironmentVariables</key>
	<dict>
%s	</dict>
	<key>StandardErrorPath</key>
	<string>%s</string>
</dict>
</plist>
`, timerLabel, escapeXML(binary), timerInterval, variables.String(), escapeXML(filepath.Join(home, "Library", "Logs", timerUnit+".log")))
		return map[string]string{launchAgentFile(home): plist}
	}
	var environment strings.Builder
	for _, name := range names {
		fmt.Fprintf(&environment, "Environment=%s\n", quoteSystemd(name+"="+env[name]))
	}
	units := filepath.Join(home, ".config", "systemd", "user")
	return map[string]string{
		filepath.Join(units, timerUnit+".service"): fmt.Sprintf(`[Unit]
Description=Sync pitwall's state dir with its git remote

[Service]
Type=oneshot
ExecStart=%s sync
%s`, quoteSystemd(binary), environment.String()),
		filepath.Join(units, timerUnit+".timer"): fmt.Sprintf(`[Unit]
Description=Sync pitwall's state dir with its git remote every two minutes

[Timer]
OnBootSec=1min
OnUnitActiveSec=%ds

[Install]
WantedBy=timers.target
`, timerInterval),
	}
}

func launchAgentFile(home string) string {
	return filepath.Join(home, "Library", "LaunchAgents", timerLabel+".plist")
}

func escapeXML(text string) string {
	var escaped bytes.Buffer
	xml.EscapeText(&escaped, []byte(text))
	return escaped.String()
}

// quoteSystemd quotes a word for a unit file, where % starts a specifier.
func quoteSystemd(word string) string {
	word = strings.NewReplacer(`\`, `\\`, `"`, `\"`, `%`, `%%`).Replace(word)
	return `"` + word + `"`
}

// TimerEnvironment is what the timer's sync needs of this shell's environment: the PATH git is on,
// and the state dir's XDG_STATE_HOME when one is set.
func TimerEnvironment() map[string]string {
	env := map[string]string{"PATH": os.Getenv("PATH")}
	if stateHome := os.Getenv("XDG_STATE_HOME"); stateHome != "" {
		env["XDG_STATE_HOME"] = stateHome
	}
	return env
}

// StartTimer writes the timer's files for this OS and starts it, in place of any it replaces.
func StartTimer(home, binary string) ([]string, error) {
	files := TimerFiles(runtime.GOOS, home, binary, TimerEnvironment())
	paths := slices.Sorted(maps.Keys(files))
	for _, path := range paths {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(path, []byte(files[path]), 0o644); err != nil {
			return nil, err
		}
	}
	if runtime.GOOS == "darwin" {
		runQuietly("launchctl", "bootout", launchdTarget())
		return paths, runQuietly("launchctl", "bootstrap", "gui/"+strconv.Itoa(os.Getuid()), launchAgentFile(home))
	}
	if err := runQuietly("systemctl", "--user", "daemon-reload"); err != nil {
		return paths, err
	}
	return paths, runQuietly("systemctl", "--user", "enable", "--now", timerUnit+".timer")
}

// StopTimer stops the timer and removes its files.
func StopTimer(home string) error {
	var err error
	if runtime.GOOS == "darwin" {
		runQuietly("launchctl", "bootout", launchdTarget())
	} else {
		runQuietly("systemctl", "--user", "disable", "--now", timerUnit+".timer")
	}
	for path := range TimerFiles(runtime.GOOS, home, "", nil) {
		if removeErr := os.Remove(path); removeErr != nil && !os.IsNotExist(removeErr) {
			err = removeErr
		}
	}
	if runtime.GOOS != "darwin" {
		runQuietly("systemctl", "--user", "daemon-reload")
	}
	return err
}

// TimerInstalled is whether this machine has the timer's files.
func TimerInstalled(home string) bool {
	for path := range TimerFiles(runtime.GOOS, home, "", nil) {
		if _, err := os.Stat(path); err != nil {
			return false
		}
	}
	return true
}

func launchdTarget() string { return "gui/" + strconv.Itoa(os.Getuid()) + "/" + timerLabel }

func runQuietly(name string, args ...string) error {
	output, err := exec.Command(name, args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s %s: %s", name, strings.Join(args, " "), cmp.Or(strings.TrimSpace(string(output)), err.Error()))
	}
	return nil
}
