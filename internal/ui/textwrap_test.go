package ui

import (
	"encoding/json"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestWrappedClosesAChangedSpanOnEachRowEveryTime(t *testing.T) {
	line := Row{Text: "one two " + ChangedSpanStart + "three four five six" + ChangedSpanEnd}
	first := Wrapped([]Row{line}, 14, nil)
	again := Wrapped([]Row{line}, 14, nil)
	if len(first) < 2 || !slices.Equal(rowTexts(first), rowTexts(again)) {
		t.Fatalf("wrapping again gave %q, not %q", rowTexts(again), rowTexts(first))
	}
	if !strings.HasSuffix(first[0].Text, ChangedSpanEnd) || strings.Count(again[1].Text, ChangedSpanStart) != 1 {
		t.Fatalf("the changed span isn't closed and reopened once: %q", rowTexts(again))
	}
}

// Rows wrapped by Python's textwrap.wrap, which the viewer used, for text of words, hyphens, dashes and indents.
func TestWrapBreaksAsPythonsTextwrap(t *testing.T) {
	data, err := os.ReadFile("testdata/textwrap.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Text   string   `json:"text"`
		Width  int      `json:"width"`
		Indent string   `json:"indent"`
		Rows   []string `json:"rows"`
	}
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		got := Wrap(c.Text, c.Width, c.Indent)
		if len(got) == 0 && len(c.Rows) == 0 {
			continue
		}
		if !reflect.DeepEqual(got, c.Rows) {
			t.Errorf("Wrap(%q, %d, %q)\n got %q\nwant %q", c.Text, c.Width, c.Indent, got, c.Rows)
		}
	}
}
