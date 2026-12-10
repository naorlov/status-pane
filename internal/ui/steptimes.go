package ui

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"time"

	"pitwall/internal/state"
	"pitwall/internal/status"
)

// FormatDuration is at most three characters: 45s, 12m, 3h, 2d.
func FormatDuration(seconds float64) string {
	for _, unit := range []struct {
		name string
		size float64
	}{{"d", 86400}, {"h", 3600}, {"m", 60}} {
		if seconds >= unit.size {
			return fmt.Sprintf("%d%s", int(seconds/unit.size), unit.name)
		}
	}
	return fmt.Sprintf("%ds", int(seconds))
}

func FormatAge(seconds float64) string {
	switch {
	case seconds < 60:
		return fmt.Sprintf("%ds", int(seconds))
	case seconds < 3600:
		return fmt.Sprintf("%dm", int(seconds/60))
	}
	return fmt.Sprintf("%dh%02dm", int(seconds/3600), int(seconds)%3600/60)
}

func everyStep(s status.Status) []status.Step {
	var steps []status.Step
	for _, step := range s.Steps {
		steps = append(steps, step)
		steps = append(steps, step.Substeps...)
	}
	return steps
}

// StepTimes holds when the viewer first saw each step current and finished, by its text, since the
// status file keeps no times. Kept in <session id>.times, so a reopened pane still knows them.
type StepTimes struct {
	file     string
	Started  map[string]float64 `json:"started"`
	Finished map[string]float64 `json:"finished"`
}

func StepTimesFor(statusFile string) *StepTimes {
	times := &StepTimes{file: state.SessionFile(statusFile, "times")}
	if data, err := os.ReadFile(times.file); err == nil {
		json.Unmarshal(data, times)
	}
	if times.Started == nil {
		times.Started = map[string]float64{}
	}
	if times.Finished == nil {
		times.Finished = map[string]float64{}
	}
	return times
}

func unixSeconds(t time.Time) float64 { return float64(t.UnixNano()) / 1e9 }

func (t *StepTimes) Record(s status.Status, now time.Time) {
	started, finished := maps.Clone(t.Started), maps.Clone(t.Finished)
	for _, step := range everyStep(s) {
		if _, seen := t.Started[step.Text]; step.IsCurrent() && !seen {
			t.Started[step.Text] = unixSeconds(now)
		}
		if step.State == "x" {
			if _, seen := t.Finished[step.Text]; !seen {
				t.Finished[step.Text] = unixSeconds(now)
			}
		} else {
			delete(t.Finished, step.Text)
		}
	}
	if !maps.Equal(started, t.Started) || !maps.Equal(finished, t.Finished) {
		data, _ := json.Marshal(t)
		os.WriteFile(t.file, data, 0o644)
	}
}

// Durations are how long each step took, or has run so far, by its text; none for a step never seen current.
func (t *StepTimes) Durations(s status.Status, now time.Time) map[string]string {
	found := map[string]string{}
	for _, step := range everyStep(s) {
		start, ok := t.Started[step.Text]
		if !ok {
			continue
		}
		switch {
		case step.State == "x":
			if end, ok := t.Finished[step.Text]; ok {
				found[step.Text] = FormatDuration(end - start)
			}
		case step.IsCurrent():
			found[step.Text] = FormatDuration(unixSeconds(now) - start)
		}
	}
	return found
}
