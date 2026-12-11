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

type stepWithItem struct {
	item string
	step status.Step
}

// everyStep is each step and substep with its item, as status.Layout names it.
func everyStep(s status.Status) []stepWithItem {
	var steps []stepWithItem
	for _, step := range s.Steps {
		steps = append(steps, stepWithItem{step.Text, step})
		for _, substep := range step.Substeps {
			steps = append(steps, stepWithItem{status.StepItem(substep.Text, step.Subagent), substep})
		}
	}
	return steps
}

// StepTimes holds when the viewer first saw each step current and finished, by its item, since the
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
	for _, each := range everyStep(s) {
		item, step := each.item, each.step
		if _, seen := t.Started[item]; step.IsCurrent() && !seen {
			t.Started[item] = unixSeconds(now)
		}
		if step.State == "x" {
			if _, seen := t.Finished[item]; !seen {
				t.Finished[item] = unixSeconds(now)
			}
		} else {
			delete(t.Finished, item)
		}
	}
	if !maps.Equal(started, t.Started) || !maps.Equal(finished, t.Finished) {
		data, _ := json.Marshal(t)
		os.WriteFile(t.file, data, 0o644)
	}
}

// Durations are how long each step took, or has run so far, by its item; none for a step never seen current.
func (t *StepTimes) Durations(s status.Status, now time.Time) map[string]string {
	found := map[string]string{}
	for _, each := range everyStep(s) {
		item, step := each.item, each.step
		start, ok := t.Started[item]
		if !ok {
			continue
		}
		switch {
		case step.State == "x":
			if end, ok := t.Finished[item]; ok {
				found[item] = FormatDuration(end - start)
			}
		case step.IsCurrent():
			found[item] = FormatDuration(unixSeconds(now) - start)
		}
	}
	return found
}
