package ui

import (
	"strconv"
	"strings"

	"github.com/rivo/uniseg"
)

// Attr is how a cell is drawn: the curses attributes the viewer drew with, and a colour pair.
type Attr uint32

const (
	Bold Attr = 1 << iota
	Dim
	Underline
	Reverse
	Strike
)

const (
	colorShift      = 8
	ColorMask  Attr = 0xff << colorShift
)

// The colour pairs, each a foreground on the terminal's own background.
const (
	CurrentColor = iota + 1
	WaitingColor
	QueuedColor
	ContradictedColor
	ItemNumberColor
	AddedColor
	// A code block's keywords, strings, numbers and constants, functions, and types.
	CodeKeywordColor
	CodeStringColor
	CodeConstantColor
	CodeFunctionColor
	CodeTypeColor
)

// The 16 basic ANSI colours, which the tests read back from tmux as they are written.
var pairForegrounds = map[int]int{CurrentColor: 3, WaitingColor: 5, QueuedColor: 6, ContradictedColor: 1, ItemNumberColor: 4, AddedColor: 2,
	CodeKeywordColor: 5, CodeStringColor: 2, CodeConstantColor: 6, CodeFunctionColor: 4, CodeTypeColor: 3}

func Pair(n int) Attr { return Attr(n) << colorShift }

func (a Attr) Pair() int { return int(a&ColorMask) >> colorShift }

func (a Attr) WithPair(n int) Attr { return a&^ColorMask | Pair(n) }

// SGR is the escape that sets the attributes, from a reset.
func (a Attr) SGR() string {
	codes := []string{"0"}
	for _, flag := range []struct {
		attr Attr
		code string
	}{{Bold, "1"}, {Dim, "2"}, {Underline, "4"}, {Reverse, "7"}, {Strike, "9"}} {
		if a&flag.attr != 0 {
			codes = append(codes, flag.code)
		}
	}
	if foreground, ok := pairForegrounds[a.Pair()]; ok {
		codes = append(codes, strconv.Itoa(30+foreground))
	}
	return "\x1b[" + strings.Join(codes, ";") + "m"
}

type cell struct {
	// A grapheme, or empty in the second column of a wide one.
	content string
	attr    Attr
	link    string
	// An SGR drawn in place of attr's, for a cell copied from another program's screen with its colours.
	sgr string
}

// Screen is the frame being drawn, cell by cell, as curses drew it.
type Screen struct {
	Width, Height int
	rows          [][]cell
	CursorY       int
	CursorX       int
}

func NewScreen(width, height int) *Screen {
	s := &Screen{Width: width, Height: height, rows: make([][]cell, height)}
	for y := range s.rows {
		s.rows[y] = make([]cell, width)
		for x := range s.rows[y] {
			s.rows[y][x] = cell{content: " "}
		}
	}
	return s
}

// AddNStr writes text at row y from column x, at most n columns of it, and never past the right edge.
func (s *Screen) AddNStr(y, x int, text string, n int, attr Attr) {
	if y < 0 || y >= s.Height || x < 0 {
		return
	}
	end := min(x+n, s.Width)
	graphemes := uniseg.NewGraphemes(text)
	for graphemes.Next() {
		cluster := graphemes.Str()
		width := graphemes.Width()
		if width == 0 {
			width = 1
		}
		if x+width > end {
			break
		}
		s.rows[y][x] = cell{content: cluster, attr: attr}
		for i := 1; i < width; i++ {
			s.rows[y][x+i] = cell{attr: attr}
		}
		x += width
	}
}

// SetCell puts a grapheme of width columns at y, x, drawn with sgr, as another program's screen has it.
func (s *Screen) SetCell(y, x int, content string, width int, sgr string) {
	if y < 0 || y >= s.Height || x < 0 || x+max(width, 1) > s.Width {
		return
	}
	s.rows[y][x] = cell{content: content, sgr: sgr}
	for i := 1; i < width; i++ {
		s.rows[y][x+i] = cell{sgr: sgr}
	}
}

func (s *Screen) AddStr(y, x int, text string, attr Attr) { s.AddNStr(y, x, text, s.Width, attr) }

// SetAttr changes the attributes of n cells from column x, keeping their text.
func (s *Screen) SetAttr(y, x, n int, attr Attr) {
	if y < 0 || y >= s.Height {
		return
	}
	for i := max(x, 0); i < min(x+n, s.Width); i++ {
		s.rows[y][i].attr = attr
	}
}

func (s *Screen) AttrAt(y, x int) Attr {
	if y < 0 || y >= s.Height || x < 0 || x >= s.Width {
		return 0
	}
	return s.rows[y][x].attr
}

// SetLink makes n cells from column x a hyperlink to url.
func (s *Screen) SetLink(y, x, n int, url string) {
	if y < 0 || y >= s.Height {
		return
	}
	for i := max(x, 0); i < min(x+n, s.Width); i++ {
		s.rows[y][i].link = url
	}
}

func (s *Screen) LinkAt(y, x int) string {
	if y < 0 || y >= s.Height || x < 0 || x >= s.Width {
		return ""
	}
	return s.rows[y][x].link
}

// Text is row y as shown, one character a column: a wide character's second column adds nothing.
func (s *Screen) Text(y int) string {
	var out strings.Builder
	for _, c := range s.rows[y] {
		out.WriteString(c.content)
	}
	return out.String()
}

// ContentAt is the grapheme in the cell at y, x: empty in the second column of a wide one, or off the screen.
func (s *Screen) ContentAt(y, x int) string {
	if y < 0 || y >= s.Height || x < 0 || x >= s.Width {
		return ""
	}
	return s.rows[y][x].content
}

func graphemes(text string) []string {
	var found []string
	state := -1
	for text != "" {
		var cluster string
		cluster, text, _, state = uniseg.FirstGraphemeClusterInString(text, state)
		found = append(found, cluster)
	}
	return found
}

func (s *Screen) Move(y, x int) { s.CursorY, s.CursorX = y, x }

// Render is the frame as text with SGR and OSC 8 escapes, which the terminal renderer reads back into cells.
func (s *Screen) Render() string {
	var out strings.Builder
	ids := map[string]int{}
	for y, row := range s.rows {
		if y > 0 {
			out.WriteByte('\n')
		}
		last := len(row)
		for last > 0 && row[last-1] == (cell{content: " "}) {
			last--
		}
		reset := Attr(0).SGR()
		sgr := reset
		link := ""
		for _, c := range row[:last] {
			if c.link != link {
				if c.link == "" {
					out.WriteString("\x1b]8;;\x1b\\")
				} else {
					id, ok := ids[c.link]
					if !ok {
						id = len(ids)
						ids[c.link] = id
					}
					out.WriteString("\x1b]8;id=pitwall-" + strconv.Itoa(id) + ";" + c.link + "\x1b\\")
				}
				link = c.link
			}
			cellSGR := c.attr.SGR()
			if c.sgr != "" {
				cellSGR = reset + c.sgr
			}
			if cellSGR != sgr {
				out.WriteString(cellSGR)
				sgr = cellSGR
			}
			out.WriteString(c.content)
		}
		if link != "" {
			out.WriteString("\x1b]8;;\x1b\\")
		}
		if sgr != reset {
			out.WriteString(reset)
		}
	}
	return out.String()
}
