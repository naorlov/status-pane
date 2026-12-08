package plans

import (
	"reflect"
	"testing"
)

// The expected spans are what the Python viewer's changed_spans gives on the same lines.
func TestChangedSpans(t *testing.T) {
	for _, c := range []struct {
		old, new           string
		oldSpans, newSpans []Span
		ok                 bool
	}{
		{"Keep the plan apart from the status.", "Keep the plan apart from the status file.", []Span{}, []Span{{35, 40}}, true},
		{"the quick brown fox", "the quick red fox", []Span{{10, 15}}, []Span{{10, 13}}, true},
		{"one two three four", "one 2 three 4", []Span{{4, 7}, {14, 18}}, []Span{{4, 5}, {12, 13}}, true},
		{"return foo(bar, baz)", "return foo(bar, qux, baz)", []Span{}, []Span{{16, 21}}, true},
		// Changed words with only a space between them make one span.
		{"  x = 1", "  x = 2  # changed", []Span{{6, 7}}, []Span{{6, 18}}, true},
		// Offsets count characters, not bytes.
		{"café au lait", "café sans lait", []Span{{5, 7}}, []Span{{5, 9}}, true},
		{"a b c d e f", "a x c y e z", []Span{{2, 3}, {6, 7}, {10, 11}}, []Span{{2, 3}, {6, 7}, {10, 11}}, true},
		{"same line here", "same line here", []Span{}, []Span{}, true},
		{"abc", "xyz", nil, nil, false},
	} {
		oldSpans, newSpans, ok := ChangedSpans(c.old, c.new)
		if !reflect.DeepEqual(oldSpans, c.oldSpans) || !reflect.DeepEqual(newSpans, c.newSpans) || ok != c.ok {
			t.Errorf("ChangedSpans(%q, %q) = %v %v %v, want %v %v %v", c.old, c.new, oldSpans, newSpans, ok, c.oldSpans, c.newSpans, c.ok)
		}
	}
}

func TestChangedSpansByLinePairsRemovedLinesWithAsManyAdded(t *testing.T) {
	visible := []Line{
		{Text: "​-old one here", InCode: true},
		{Text: "-second line ok", InCode: true},
		{Text: "​+new one here", InCode: true},
		{Text: "+second line ok", InCode: true},
		// Sharing too little: no entry.
		{Text: "-abc", InCode: true},
		{Text: "+xyz", InCode: true},
		// Removed without as many added: not paired.
		{Text: "-only removed", InCode: true},
		{Text: " context", InCode: true},
		// Not shown as code: not a diff line.
		{Text: "-not code"},
		{Text: "+not code"},
	}
	want := map[int][]Span{0: {{2, 5}}, 2: {{2, 5}}, 1: {}, 3: {}}
	if got := ChangedSpansByLine(visible); !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}
