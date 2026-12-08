// Package difflib ports the parts of Python's difflib the viewer uses, block for block: the same
// longest match on ties, and the autojunk heuristic, so a diff of the same sequences finds the same
// matching blocks.
package difflib

import (
	"cmp"
	"slices"
)

type Match struct{ A, B, Size int }

// OpCode turns a[I1:I2] into b[J1:J2]; Tag is "replace", "delete", "insert" or "equal".
type OpCode struct {
	Tag            string
	I1, I2, J1, J2 int
}

// SequenceMatcher is Python's, without isjunk, which the viewer never passes.
type SequenceMatcher[T comparable] struct {
	a, b     []T
	autojunk bool
	// Where each element of b is, without the popular ones autojunk leaves out.
	b2j            map[T][]int
	fullBCount     map[T]int
	matchingBlocks []Match
}

// New matches a against b. With autojunk, as Python's default, an element that makes up more than
// 1% of a b of 200 or more is never the start of a match, only part of one grown from either side.
func New[T comparable](a, b []T, autojunk bool) *SequenceMatcher[T] {
	m := &SequenceMatcher[T]{a: a, b: b, autojunk: autojunk, b2j: map[T][]int{}}
	for i, element := range b {
		m.b2j[element] = append(m.b2j[element], i)
	}
	if autojunk && len(b) >= 200 {
		most := len(b)/100 + 1
		for element, indexes := range m.b2j {
			if len(indexes) > most {
				delete(m.b2j, element)
			}
		}
	}
	return m
}

// SetSeq1 matches another a against the same b.
func (m *SequenceMatcher[T]) SetSeq1(a []T) {
	m.a, m.matchingBlocks = a, nil
}

// FindLongestMatch is the longest block of a[alo:ahi] equal to one of b[blo:bhi]; of those, the one
// that starts first in a, then first in b.
func (m *SequenceMatcher[T]) FindLongestMatch(alo, ahi, blo, bhi int) Match {
	a, b := m.a, m.b
	besti, bestj, bestSize := alo, blo, 0
	lengths := map[int]int{}
	for i := alo; i < ahi; i++ {
		newLengths := map[int]int{}
		for _, j := range m.b2j[a[i]] {
			if j < blo {
				continue
			}
			if j >= bhi {
				break
			}
			k := lengths[j-1] + 1
			newLengths[j] = k
			if k > bestSize {
				besti, bestj, bestSize = i-k+1, j-k+1, k
			}
		}
		lengths = newLengths
	}
	// Grown over the popular elements on either side, which b2j left out.
	for besti > alo && bestj > blo && a[besti-1] == b[bestj-1] {
		besti, bestj, bestSize = besti-1, bestj-1, bestSize+1
	}
	for besti+bestSize < ahi && bestj+bestSize < bhi && a[besti+bestSize] == b[bestj+bestSize] {
		bestSize++
	}
	return Match{besti, bestj, bestSize}
}

// MatchingBlocks are the blocks a and b share, in order, adjacent ones joined, ending with
// {len(a), len(b), 0}.
func (m *SequenceMatcher[T]) MatchingBlocks() []Match {
	if m.matchingBlocks != nil {
		return m.matchingBlocks
	}
	type bounds struct{ alo, ahi, blo, bhi int }
	queue := []bounds{{0, len(m.a), 0, len(m.b)}}
	var blocks []Match
	for len(queue) > 0 {
		q := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		x := m.FindLongestMatch(q.alo, q.ahi, q.blo, q.bhi)
		if x.Size == 0 {
			continue
		}
		blocks = append(blocks, x)
		if q.alo < x.A && q.blo < x.B {
			queue = append(queue, bounds{q.alo, x.A, q.blo, x.B})
		}
		if x.A+x.Size < q.ahi && x.B+x.Size < q.bhi {
			queue = append(queue, bounds{x.A + x.Size, q.ahi, x.B + x.Size, q.bhi})
		}
	}
	slices.SortFunc(blocks, func(x, y Match) int {
		return cmp.Or(cmp.Compare(x.A, y.A), cmp.Compare(x.B, y.B), cmp.Compare(x.Size, y.Size))
	})
	var joined []Match
	last := Match{}
	for _, x := range blocks {
		if last.A+last.Size == x.A && last.B+last.Size == x.B {
			last.Size += x.Size
			continue
		}
		if last.Size > 0 {
			joined = append(joined, last)
		}
		last = x
	}
	if last.Size > 0 {
		joined = append(joined, last)
	}
	m.matchingBlocks = append(joined, Match{len(m.a), len(m.b), 0})
	return m.matchingBlocks
}

func (m *SequenceMatcher[T]) OpCodes() []OpCode {
	var codes []OpCode
	i, j := 0, 0
	for _, x := range m.MatchingBlocks() {
		tag := ""
		switch {
		case i < x.A && j < x.B:
			tag = "replace"
		case i < x.A:
			tag = "delete"
		case j < x.B:
			tag = "insert"
		}
		if tag != "" {
			codes = append(codes, OpCode{tag, i, x.A, j, x.B})
		}
		i, j = x.A+x.Size, x.B+x.Size
		if x.Size > 0 {
			codes = append(codes, OpCode{"equal", x.A, i, x.B, j})
		}
	}
	return codes
}

func (m *SequenceMatcher[T]) Ratio() float64 {
	matches := 0
	for _, x := range m.MatchingBlocks() {
		matches += x.Size
	}
	return ratio(matches, len(m.a)+len(m.b))
}

// QuickRatio is an upper bound on Ratio, from the elements a and b share in any order.
func (m *SequenceMatcher[T]) QuickRatio() float64 {
	if m.fullBCount == nil {
		m.fullBCount = map[T]int{}
		for _, element := range m.b {
			m.fullBCount[element]++
		}
	}
	available := map[T]int{}
	matches := 0
	for _, element := range m.a {
		count, seen := available[element]
		if !seen {
			count = m.fullBCount[element]
		}
		available[element] = count - 1
		if count > 0 {
			matches++
		}
	}
	return ratio(matches, len(m.a)+len(m.b))
}

// RealQuickRatio is an upper bound on QuickRatio, from the lengths alone.
func (m *SequenceMatcher[T]) RealQuickRatio() float64 {
	return ratio(min(len(m.a), len(m.b)), len(m.a)+len(m.b))
}

func ratio(matches, length int) float64 {
	if length == 0 {
		return 1
	}
	return 2 * float64(matches) / float64(length)
}

// CloseMatches is Python's get_close_matches: up to n of possibilities whose ratio to word is at
// least cutoff, best first, compared character by character with autojunk.
func CloseMatches(word string, possibilities []string, n int, cutoff float64) []string {
	type scored struct {
		score float64
		text  string
	}
	var found []scored
	m := New([]rune(nil), []rune(word), true)
	for _, x := range possibilities {
		m.SetSeq1([]rune(x))
		if m.RealQuickRatio() >= cutoff && m.QuickRatio() >= cutoff && m.Ratio() >= cutoff {
			found = append(found, scored{m.Ratio(), x})
		}
	}
	slices.SortStableFunc(found, func(x, y scored) int {
		return cmp.Or(cmp.Compare(y.score, x.score), cmp.Compare(y.text, x.text))
	})
	var best []string
	for _, x := range found[:min(n, len(found))] {
		best = append(best, x.text)
	}
	return best
}
