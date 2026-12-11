package main

import (
	"bytes"
	"errors"
	"io"
	"os/exec"
	"strings"
	"time"

	"pitwall/internal/ratelimits"
)

// statusLine is Claude Code's status line command: it keeps the rate limits in the JSON on stdin for
// the pane, then runs the status line command it wraps, if any, on the same JSON, and prints what
// that prints.
func statusLine(wrapped []string, stdin io.Reader, stdout, stderr io.Writer) int {
	input, _ := io.ReadAll(stdin)
	ratelimits.SaveRateLimits(input, time.Now())
	if len(wrapped) == 0 {
		return 0
	}
	command := exec.Command("sh", "-c", strings.Join(wrapped, " "))
	command.Stdin, command.Stdout, command.Stderr = bytes.NewReader(input), stdout, stderr
	if err := command.Run(); err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return exit.ExitCode()
		}
		return 1
	}
	return 0
}
