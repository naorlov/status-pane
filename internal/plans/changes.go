package plans

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"pitwall/internal/difflib"
)

// Span is a part of a line, as offsets in characters.
type Span struct{ Start, End int }

// ChangedSpans are the words where a removed line and the added line after it differ, as spans of
// each; false when they share too little for the spans to help.
func ChangedSpans(oldLine, newLine string) (oldSpans, newSpans []Span, ok bool) {
	oldWords, newWords := words(oldLine), words(newLine)
	oldEnds, newEnds := wordEnds(oldWords), wordEnds(newWords)
	matcher := difflib.New(oldWords, newWords, false)
	shared := 0
	for _, block := range matcher.MatchingBlocks() {
		shared += oldEnds[block.A+block.Size] - oldEnds[block.A]
	}
	if shared < 4 {
		return nil, nil, false
	}
	oldSpans, newSpans = []Span{}, []Span{}
	// The word each span ends before, to tell what lies between it and the next.
	var oldSpanEndWord, newSpanEndWord int
	addSpan := func(spans *[]Span, spanEndWord *int, ends []int, words []string, start, end int) {
		if start == end {
			return
		}
		// Two changed words with only a space between them are one span.
		if len(*spans) > 0 && strip(strings.Join(words[*spanEndWord:start], "")) == "" {
			(*spans)[len(*spans)-1].End = ends[end]
		} else {
			*spans = append(*spans, Span{ends[start], ends[end]})
		}
		*spanEndWord = end
	}
	for _, code := range matcher.OpCodes() {
		if code.Tag == "equal" {
			continue
		}
		addSpan(&oldSpans, &oldSpanEndWord, oldEnds, oldWords, code.I1, code.I2)
		addSpan(&newSpans, &newSpanEndWord, newEnds, newWords, code.J1, code.J2)
	}
	return oldSpans, newSpans, true
}

// ChangedSpansByLine pairs each run of removed lines in a diff shown as code with as many added
// lines right after it, and gives where each pair differs, by line index. A pair that shares too
// little has no entry; one that doesn't differ has an empty one.
func ChangedSpansByLine(visible []Line) map[int][]Span {
	spans := map[int][]Span{}
	kinds := make([]string, len(visible))
	for i, line := range visible {
		if line.InCode {
			kinds[i] = firstCharacter(strings.TrimLeft(line.Text, "\u200b"))
		}
	}
	for index := 0; index < len(visible); {
		removed := 0
		for index+removed < len(visible) && kinds[index+removed] == "-" {
			removed++
		}
		added := 0
		for removed > 0 && index+removed+added < len(visible) && kinds[index+removed+added] == "+" {
			added++
		}
		if removed > 0 && removed == added {
			for old := index; old < index+removed; old++ {
				replacement := old + removed
				oldSource, newSource := []rune(visible[old].Text), []rune(visible[replacement].Text)
				// Past the + or - (and a zero-width space before it) that the two never share.
				oldSkip, newSkip := diffMarkWidth(oldSource), diffMarkWidth(newSource)
				if oldSpans, newSpans, ok := ChangedSpans(string(oldSource[oldSkip:]), string(newSource[newSkip:])); ok {
					spans[old], spans[replacement] = shifted(oldSpans, oldSkip), shifted(newSpans, newSkip)
				}
			}
		}
		index += max(removed+added, 1)
	}
	return spans
}

func diffMarkWidth(source []rune) int {
	width := 0
	for width < len(source) && source[width] == '\u200b' {
		width++
	}
	return width + 1
}

func shifted(spans []Span, by int) []Span {
	moved := make([]Span, len(spans))
	for i, span := range spans {
		moved[i] = Span{span.Start + by, span.End + by}
	}
	return moved
}

func firstCharacter(s string) string {
	_, size := utf8.DecodeRuneInString(s)
	return s[:size]
}

// words splits text as \w+|\s+|[^\w\s] does in Python: runs of word characters, runs of spaces,
// and any other character on its own.
func words(text string) []string {
	var found []string
	for i := 0; i < len(text); {
		r, size := utf8.DecodeRuneInString(text[i:])
		end := i + size
		var same func(rune) bool
		switch {
		case isWordCharacter(r):
			same = isWordCharacter
		case isSpace(r):
			same = isSpace
		}
		for same != nil && end < len(text) {
			next, nextSize := utf8.DecodeRuneInString(text[end:])
			if !same(next) {
				break
			}
			end += nextSize
		}
		found = append(found, text[i:end])
		i = end
	}
	return found
}

func isWordCharacter(r rune) bool { return unicode.IsLetter(r) || unicode.IsNumber(r) || r == '_' }

// wordEnds are where each word ends in characters, after a 0 for where the first starts.
func wordEnds(words []string) []int {
	ends := make([]int, len(words)+1)
	for i, word := range words {
		ends[i+1] = ends[i] + utf8.RuneCountInString(word)
	}
	return ends
}
