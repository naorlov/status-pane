package ui

import (
	"fmt"
	"os"
	"strings"
	"time"

	"pitwall/internal/state"
)

// ProfileVariable names the file the pane writes a line per frame to, with what the frame was for
// and how long each part of it took; "off" writes none. By default it is the session's .profile.
const ProfileVariable = "PITWALL_PROFILE"

// A profile past this size is moved to .old, so it never grows without bound.
const profileMaxSize = 4 << 20

// frameProfile times the parts of the frame being made, from the message that started it to the view.
type frameProfile struct {
	// The profile the frame's line goes to, "" while profiling is off.
	path    string
	cause   string
	started time.Time
	parts   []string
}

func profileFile(statusFile string) string {
	switch path := os.Getenv(ProfileVariable); path {
	case "off":
		return ""
	case "":
		return state.WithSuffix(statusFile, ".profile")
	default:
		return path
	}
}

func (p *frameProfile) begin(msg any, path string) {
	p.path, p.cause, p.started, p.parts = path, strings.TrimPrefix(fmt.Sprintf("%T", msg), "ui."), time.Now(), p.parts[:0]
}

// part starts timing a part of the frame, and the function it returns ends it.
func (p *frameProfile) part(name string) func() {
	if p.path == "" {
		return func() {}
	}
	started := time.Now()
	return func() { p.parts = append(p.parts, name+"="+milliseconds(time.Since(started))) }
}

// write adds the frame's line to the profile: its time, cause, total and parts.
func (p *frameProfile) write() {
	if p.path == "" || p.started.IsZero() {
		return
	}
	line := fmt.Sprintf("%s %s total=%s %s\n", p.started.Format("15:04:05.000"), p.cause, milliseconds(time.Since(p.started)), strings.Join(p.parts, " "))
	p.started = time.Time{}
	if info, err := os.Stat(p.path); err == nil && info.Size() > profileMaxSize {
		os.Rename(p.path, p.path+".old")
	}
	if file, err := os.OpenFile(p.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644); err == nil {
		file.WriteString(line)
		file.Close()
	}
}

func milliseconds(d time.Duration) string {
	return fmt.Sprintf("%.1fms", float64(d.Microseconds())/1000)
}
