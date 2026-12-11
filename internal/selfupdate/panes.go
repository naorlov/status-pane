package selfupdate

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// RuntimeDir is where pitwall keeps what lasts only while it runs: under $XDG_RUNTIME_DIR, or the
// user's own folder in the temp dir.
func RuntimeDir() string {
	if dir := os.Getenv("XDG_RUNTIME_DIR"); dir != "" {
		return filepath.Join(dir, "pitwall")
	}
	return filepath.Join(os.TempDir(), fmt.Sprintf("pitwall-%d", os.Getuid()))
}

func panesDir() string { return filepath.Join(RuntimeDir(), "panes") }

// A pane's record is its clone and when its process started, which tells it from a later process
// given the same pid; a pane restarted on new code keeps both, as exec keeps the process.
func paneRecord(clone string, pid int) string {
	return clone + "\n" + processStartTime(pid) + "\n"
}

// processStartTime is when the process started, as ps says; "" for no such process.
func processStartTime(pid int) string {
	out, err := exec.Command("ps", "-o", "lstart=", "-p", strconv.Itoa(pid)).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// RecordPane notes this process as a pane running from clone, for /update in another pane to
// restart it, and gives what forgets it again, for when the pane exits.
func RecordPane(clone string) (forget func()) {
	path := filepath.Join(panesDir(), strconv.Itoa(os.Getpid()))
	if clone == "" || os.MkdirAll(panesDir(), 0o700) != nil {
		return func() {}
	}
	os.WriteFile(path+".writing", []byte(paneRecord(clone, os.Getpid())), 0o600)
	os.Rename(path+".writing", path)
	return func() { os.Remove(path) }
}

// OtherPanes are the pids of the panes running from clone, besides this one, lowest first. A
// record whose process has gone, or is another process now, is removed.
func OtherPanes(clone string) []int {
	entries, _ := os.ReadDir(panesDir())
	var pids []int
	for _, entry := range entries {
		pid, err := strconv.Atoi(entry.Name())
		if err != nil || pid == os.Getpid() {
			continue
		}
		path := filepath.Join(panesDir(), entry.Name())
		record, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		recordedClone, _, _ := strings.Cut(string(record), "\n")
		if string(record) != paneRecord(recordedClone, pid) {
			os.Remove(path)
			continue
		}
		if recordedClone == clone {
			pids = append(pids, pid)
		}
	}
	return pids
}

// RestartPane has the pane with pid build its code again and restart on it, and waits up to
// timeout for it to come back, which it does by writing its record again; false when it didn't.
func RestartPane(pid int, timeout time.Duration) bool {
	path := filepath.Join(panesDir(), strconv.Itoa(pid))
	before, err := os.Stat(path)
	if err != nil || syscall.Kill(pid, syscall.SIGUSR1) != nil {
		return false
	}
	for deadline := time.Now().Add(timeout); time.Now().Before(deadline); time.Sleep(200 * time.Millisecond) {
		if after, err := os.Stat(path); err == nil && after.ModTime().After(before.ModTime()) {
			return true
		}
	}
	return false
}
