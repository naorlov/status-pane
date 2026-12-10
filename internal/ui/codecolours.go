package ui

import (
	"strings"
	"unicode/utf8"

	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"

	"pitwall/internal/memo"
)

// ColourSpan is part of a row's text, from rune Start to End, drawn in Attr's colour.
type ColourSpan struct {
	Start, End int
	Attr       Attr
}

// highlightedBlock is a code block's lines as drawn, two columns in with tabs expanded, and the
// coloured spans on each; ok is false when the block's language is unknown.
type highlightedBlock struct {
	texts   []string
	colours [][]ColourSpan
	ok      bool
}

type codeBlockKey struct{ language, text string }

// Lexing goes by the whole block, since a token can span lines; a block is lexed again only when it changes.
var highlightedBlockCache = memo.New[codeBlockKey, highlightedBlock](1000)

// highlightCode colours the lines of a code block in language, by chroma's lexer for it.
func highlightCode(language string, lines []string) (highlightedBlock, bool) {
	block := highlightedBlockCache.Get(codeBlockKey{language, strings.Join(lines, "\n")}, func(key codeBlockKey) highlightedBlock {
		return lexBlock(key.language, lines)
	})
	return block, block.ok
}

func lexBlock(language string, lines []string) highlightedBlock {
	lexer := lexers.Get(language)
	if lexer == nil {
		return highlightedBlock{}
	}
	tokens, err := chroma.Coalesce(lexer).Tokenise(nil, strings.Join(lines, "\n")+"\n")
	if err != nil {
		return highlightedBlock{}
	}
	// Each line's runes' attributes, as the tokens over them give them.
	attrs := make([][]Attr, len(lines))
	line := 0
	for token := tokens(); token != chroma.EOF; token = tokens() {
		attr := codeTokenAttr(token.Type)
		for _, r := range token.Value {
			if r == '\n' {
				line++
			} else if line < len(lines) {
				attrs[line] = append(attrs[line], attr)
			}
		}
	}
	block := highlightedBlock{texts: make([]string, len(lines)), colours: make([][]ColourSpan, len(lines)), ok: true}
	for i, source := range lines {
		if len(attrs[i]) != utf8.RuneCountInString(source) {
			// The lexer changed the line's text; it is drawn without colours.
			attrs[i] = make([]Attr, utf8.RuneCountInString(source))
		}
		block.texts[i], block.colours[i] = colourLine(source, attrs[i])
	}
	return block
}

// colourLine is a code line as drawn, two columns in with its tabs expanded as wrapping expands
// them, and its runs of coloured runes.
func colourLine(source string, attrs []Attr) (string, []ColourSpan) {
	var text strings.Builder
	text.WriteString("  ")
	column := 2
	var spans []ColourSpan
	for i, r := range []rune(source) {
		width := 1
		if r == '\t' {
			width = 8 - column%8
			text.WriteString(strings.Repeat(" ", width))
		} else {
			text.WriteRune(r)
		}
		if attr := attrs[i]; attr != 0 {
			if last := len(spans) - 1; last >= 0 && spans[last].End == column && spans[last].Attr == attr {
				spans[last].End += width
			} else {
				spans = append(spans, ColourSpan{column, column + width, attr})
			}
		}
		column += width
	}
	return text.String(), spans
}

// codeTokenAttr is how a token is drawn: in one of the terminal's own colours, as the rest of the
// pane is, so it follows the terminal's theme; comments dimmed, and the rest plain.
func codeTokenAttr(t chroma.TokenType) Attr {
	switch {
	case t.InCategory(chroma.Comment):
		return Dim
	case t == chroma.KeywordType || t == chroma.NameClass || t == chroma.NameTag:
		return Pair(CodeTypeColor)
	case t == chroma.KeywordConstant || t.InSubCategory(chroma.LiteralNumber):
		return Pair(CodeConstantColor)
	case t.InCategory(chroma.Keyword):
		return Pair(CodeKeywordColor)
	case t == chroma.NameFunction || t == chroma.NameBuiltin || t == chroma.NameBuiltinPseudo:
		return Pair(CodeFunctionColor)
	case t.InSubCategory(chroma.LiteralString):
		return Pair(CodeStringColor)
	case t == chroma.GenericInserted:
		return Pair(AddedColor)
	case t == chroma.GenericDeleted:
		return Pair(ContradictedColor)
	case t == chroma.GenericHeading || t == chroma.GenericSubheading:
		return Pair(CodeConstantColor)
	}
	return 0
}
