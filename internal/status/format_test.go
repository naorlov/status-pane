package status

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

type expectedStep struct {
	State    string         `json:"state"`
	Text     string         `json:"text"`
	Subagent string         `json:"subagent,omitempty"`
	Substeps []expectedStep `json:"substeps,omitempty"`
}

type expectedQuestion struct {
	Text    string   `json:"text"`
	Options []string `json:"options,omitempty"`
}

type expectedReading struct {
	Goal           string             `json:"goal"`
	Questions      []expectedQuestion `json:"questions"`
	NothingWaits   []string           `json:"nothing_waits"`
	Steps          []expectedStep     `json:"steps"`
	Contradictions []string           `json:"contradictions"`
	Progress       string             `json:"progress"`
	Lines          []string           `json:"lines"`
}

func readingOf(s Status) expectedReading {
	var steps func([]Step) []expectedStep
	steps = func(from []Step) []expectedStep {
		found := []expectedStep{}
		for _, step := range from {
			found = append(found, expectedStep{step.State, step.Text, step.Subagent, nil})
			if len(step.Substeps) > 0 {
				found[len(found)-1].Substeps = steps(step.Substeps)
			}
		}
		return found
	}
	questions := []expectedQuestion{}
	for _, q := range s.Questions() {
		questions = append(questions, expectedQuestion{q.Text, q.Options})
	}
	lines := []string{}
	number := 0
	for _, line := range Layout(s, LayoutOptions{Width: 80}) {
		label := "    "
		if line.IsItem() {
			number++
			label = fmt.Sprintf("%-4s", fmt.Sprintf("@%d", number))
		}
		lines = append(lines, label+line.Text)
	}
	return expectedReading{
		Goal:           strings.Join(s.Goal, " "),
		Questions:      questions,
		NothingWaits:   append([]string{}, s.NothingWaitsLines...),
		Steps:          steps(s.Steps),
		Contradictions: append([]string{}, s.Contradictions()...),
		Progress:       s.Progress(),
		Lines:          lines,
	}
}

// Each example in docs/status-format reads as its .json beside it says.
func TestParserReadsEachFormatExampleAsDocumented(t *testing.T) {
	examples, _ := filepath.Glob("../../docs/status-format/*.md")
	if len(examples) == 0 {
		t.Fatal("no examples found")
	}
	for _, example := range examples {
		t.Run(filepath.Base(example), func(t *testing.T) {
			text, err := os.ReadFile(example)
			if err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(strings.TrimSuffix(example, ".md") + ".json")
			if err != nil {
				t.Fatal(err)
			}
			var expected expectedReading
			if err := json.Unmarshal(data, &expected); err != nil {
				t.Fatal(err)
			}
			if got := readingOf(Parse(string(text))); !reflect.DeepEqual(got, expected) {
				gotJSON, _ := json.MarshalIndent(got, "", "  ")
				t.Errorf("read as\n%s\nexpected\n%s", gotJSON, data)
			}
		})
	}
}
