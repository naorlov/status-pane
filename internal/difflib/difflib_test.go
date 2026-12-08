package difflib

import (
	"reflect"
	"strings"
	"testing"
)

// The expected values are what Python 3.13's difflib gives on the same input.

func TestOpCodes(t *testing.T) {
	got := New([]rune("qabxcd"), []rune("abycdf"), false).OpCodes()
	want := []OpCode{{"delete", 0, 1, 0, 0}, {"equal", 1, 3, 0, 2}, {"replace", 3, 4, 2, 3}, {"equal", 4, 6, 3, 5}, {"insert", 6, 6, 5, 6}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestMatchingBlocksEndWithAnEmptyOne(t *testing.T) {
	got := New([]rune("abxcd"), []rune("abcd"), false).MatchingBlocks()
	want := []Match{{0, 0, 2}, {3, 2, 2}, {5, 4, 0}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestTheLongestMatchStartsFirstInA(t *testing.T) {
	if got := New([]rune(" abcd"), []rune("abcd abcd"), false).FindLongestMatch(0, 5, 0, 9); got != (Match{0, 4, 5}) {
		t.Errorf("got %v", got)
	}
}

func TestAutojunkLeavesOutElementsCommonInALongB(t *testing.T) {
	a, b := []rune("yxxxx"), []rune(strings.Repeat("x", 200))
	if got := New(a, b, true).MatchingBlocks(); !reflect.DeepEqual(got, []Match{{5, 200, 0}}) {
		t.Errorf("with autojunk: %v", got)
	}
	if got := New(a, b, false).MatchingBlocks(); !reflect.DeepEqual(got, []Match{{1, 0, 4}, {5, 200, 0}}) {
		t.Errorf("without autojunk: %v", got)
	}
	// A match found from an element that isn't common grows over the common ones beside it.
	got := New([]rune("yxxxxzab"), []rune(strings.Repeat("x", 199)+"zab"), true).MatchingBlocks()
	if !reflect.DeepEqual(got, []Match{{1, 195, 7}, {8, 202, 0}}) {
		t.Errorf("grown: %v", got)
	}
}

func TestRatios(t *testing.T) {
	m := New([]rune("abcd"), []rune("bcde"), true)
	if m.Ratio() != 0.75 || m.QuickRatio() != 0.75 || m.RealQuickRatio() != 1 {
		t.Errorf("got %v %v %v", m.Ratio(), m.QuickRatio(), m.RealQuickRatio())
	}
	if New([]rune(""), []rune(""), true).Ratio() != 1 {
		t.Error("two empty sequences should be alike")
	}
}

func TestCloseMatchesAreTheBestFirst(t *testing.T) {
	got := CloseMatches("appel", []string{"ape", "apple", "peach", "puppy"}, 3, 0.6)
	if !reflect.DeepEqual(got, []string{"apple", "ape"}) {
		t.Errorf("got %q", got)
	}
	if got := CloseMatches("appel", []string{"ape", "apple"}, 1, 0.6); !reflect.DeepEqual(got, []string{"apple"}) {
		t.Errorf("got %q", got)
	}
	if got := CloseMatches("xyz", []string{"ape"}, 1, 0.6); got != nil {
		t.Errorf("got %q", got)
	}
}
