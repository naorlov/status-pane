package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"

	"pitwall/internal/state"
)

const testSession = "test"

const testWidth, testHeight = 60, 17

// testPane is the viewer as tests/test_viewer.py's tmux pane runs it, without the terminal: in a home
// of its own, 60 columns by 17 rows, its keys decoded from the bytes the terminal would send, and its
// screen read off the frame, which is drawn again each time it is read, as the half-second tick would.
type testPane struct {
	t     *testing.T
	home  string
	model *Model
	// How far the pane's clock runs ahead of the real one.
	ahead time.Duration
}

// newTestPane makes the pane's home, with the state dir and the session's files still to write; Open
// starts the pane on them.
func newTestPane(t *testing.T) *testPane {
	t.Helper()
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{".local/state/pitwall", ".claude", "bin"} {
		if err := os.MkdirAll(filepath.Join(home, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", "")
	// Commands in the home's bin, such as a fake osascript, come before the real ones.
	t.Setenv("PATH", filepath.Join(home, "bin")+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("PITWALL_NOTIFY", "off")
	t.Setenv("REX_BLOCK", "")
	return &testPane{t: t, home: home}
}

func (p *testPane) StatusFile() string { return state.StatusFile(testSession) }

// SessionFile is the session's file beside its status file with suffix, such as ".plan".
func (p *testPane) SessionFile(suffix string) string { return state.WithSuffix(p.StatusFile(), suffix) }

// Read is what the file at path holds; a test fails on a file that isn't there.
func (p *testPane) Read(path string) string {
	p.t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		p.t.Fatal(err)
	}
	return string(data)
}

func (p *testPane) Write(path, text string) {
	p.t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		p.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		p.t.Fatal(err)
	}
}

// WriteSteps writes a status whose current step is Step 0, with count steps planned after it, and
// waiting under Waiting on you if it isn't empty.
func (p *testPane) WriteSteps(count int, waiting string) {
	p.t.Helper()
	var text strings.Builder
	text.WriteString("# Goal\nTest\n\n")
	if waiting != "" {
		fmt.Fprintf(&text, "# Waiting on you\n- %s\n\n", waiting)
	}
	text.WriteString("# Steps\n- [>] Step 0\n")
	for n := 1; n <= count; n++ {
		fmt.Fprintf(&text, "- [ ] Step %d\n", n)
	}
	p.Write(p.StatusFile(), text.String())
}

// FakeCommand puts a shell script called name first on the pane's PATH.
func (p *testPane) FakeCommand(name, script string) {
	p.t.Helper()
	path := filepath.Join(p.home, "bin", name)
	p.Write(path, "#!/bin/sh\n"+script+"\n")
	if err := os.Chmod(path, 0o755); err != nil {
		p.t.Fatal(err)
	}
}

// Open starts the pane on the session's files, as `pitwall test` does, or again, as after a restart.
func (p *testPane) Open() *testPane { return p.OpenSession(testSession) }

func (p *testPane) OpenSession(id string) *testPane {
	p.model = New(state.StatusFile(id))
	p.model.now = func() time.Time { return time.Now().Add(p.ahead) }
	p.send(tea.WindowSizeMsg{Width: testWidth, Height: testHeight})
	return p
}

// Resize gives the pane another size, as a terminal resized does.
func (p *testPane) Resize(width, height int) { p.send(tea.WindowSizeMsg{Width: width, Height: height}) }

// Advance moves the pane's clock on by d.
func (p *testPane) Advance(d time.Duration) { p.ahead += d }

func (p *testPane) send(msg tea.Msg) { p.model.Update(msg) }

// Type sends text as the terminal would send it typed: its runes as keys, and any mouse report in it
// as the mouse.
func (p *testPane) Type(text string) {
	p.t.Helper()
	var decoder uv.EventDecoder
	for buf := []byte(text); len(buf) > 0; {
		n, event := decoder.Decode(buf)
		if n == 0 {
			p.t.Fatalf("can't decode %q", buf)
		}
		buf = buf[n:]
		switch event := event.(type) {
		case uv.KeyPressEvent:
			p.send(tea.KeyPressMsg(event))
		case uv.MouseClickEvent:
			p.send(tea.MouseClickMsg(event))
		case uv.MouseReleaseEvent:
			p.send(tea.MouseReleaseMsg(event))
		case uv.MouseMotionEvent:
			p.send(tea.MouseMotionMsg(event))
		case uv.MouseWheelEvent:
			p.send(tea.MouseWheelMsg(event))
		default:
			p.t.Fatalf("%q decodes as %T, which a terminal doesn't send as typing", text, event)
		}
	}
}

// keyBytes are what tmux sends for the key names its send-keys takes, as an xterm does.
var keyBytes = map[string]string{
	"Enter": "\r", "Escape": "\x1b", "BSpace": "\x7f", "Tab": "\t", "BTab": "\x1b[Z", "Space": " ",
	"Up": "\x1b[A", "Down": "\x1b[B", "Right": "\x1b[C", "Left": "\x1b[D",
	"Home": "\x1b[1~", "End": "\x1b[4~", "DC": "\x1b[3~",
	"PageUp": "\x1b[5~", "PPage": "\x1b[5~", "PageDown": "\x1b[6~", "NPage": "\x1b[6~",
}

var arrowFinals = map[string]string{"Up": "A", "Down": "B", "Right": "C", "Left": "D"}

// The xterm modifier parameter of S-, M- and C- and their sums.
var modifierParameters = map[string]int{"S-": 2, "M-": 3, "M-S-": 4, "C-": 5, "C-S-": 6, "C-M-": 7}

// Press sends keys named as tmux names them: Enter, C-t, S-Down, M-y and so on. A name that isn't a key
// is typed, as tmux does.
func (p *testPane) Press(keys ...string) {
	p.t.Helper()
	for _, key := range keys {
		p.Type(bytesOfKey(key))
	}
}

func bytesOfKey(key string) string {
	if bytes, ok := keyBytes[key]; ok {
		return bytes
	}
	if m := regexp.MustCompile(`^((?:[CMS]-)+)(Up|Down|Right|Left)$`).FindStringSubmatch(key); m != nil {
		if parameter, ok := modifierParameters[m[1]]; ok {
			return fmt.Sprintf("\x1b[1;%d%s", parameter, arrowFinals[m[2]])
		}
	}
	if letter, ok := strings.CutPrefix(key, "C-"); ok && len(letter) == 1 {
		return string(rune(letter[0] & 0x1f))
	}
	if letter, ok := strings.CutPrefix(key, "M-"); ok && len(letter) == 1 {
		return "\x1b" + letter
	}
	return key
}

// Paste sends text as a bracketed paste.
func (p *testPane) Paste(text string) { p.send(tea.PasteMsg{Content: text}) }

// Click presses and releases the left button on column x of row y, counted from 0.
func (p *testPane) Click(x, y int) {
	p.t.Helper()
	p.Type(fmt.Sprintf("\x1b[<0;%d;%dM\x1b[<0;%d;%dm", x+1, y+1, x+1, y+1))
}

// Rows are the screen's rows as tmux captures them: without the spaces that end them, and the
// no-break spaces the changes view glues counts with read as spaces.
func (p *testPane) Rows() []string {
	p.model.render()
	screen := p.model.frame.screen
	rows := make([]string, screen.Height)
	for y := range rows {
		rows[y] = strings.TrimRight(strings.ReplaceAll(screen.Text(y), " ", " "), " ")
	}
	return rows
}

func (p *testPane) Text() string { return strings.Join(p.Rows(), "\n") }

// WaitFor waits for the screen to match, for what the pane reads in the background, such as the
// changes, and returns it.
func (p *testPane) WaitFor(matches func(text string) bool) string {
	p.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		text := p.Text()
		if matches(text) {
			return text
		}
		if time.Now().After(deadline) {
			p.t.Fatalf("the screen never matched:\n%s", text)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func (p *testPane) InputLine() string {
	p.t.Helper()
	for _, row := range p.Rows() {
		if strings.HasPrefix(row, "❯") {
			return row
		}
	}
	p.t.Fatalf("no input line on the screen:\n%s", p.Text())
	return ""
}

// SelectedRow is the first row below the tabs drawn in reverse, without the marks the gutter may draw
// on it: ◀ for the hidden file list, ↑↓ for more lines; or empty if none is.
func (p *testPane) SelectedRow() string {
	rows := p.Rows()
	screen := p.model.frame.screen
	for y := 1; y < screen.Height; y++ {
		for _, c := range screen.rows[y] {
			if c.attr&Reverse != 0 {
				row := []rune(rows[y])
				if len(row) > 0 && strings.ContainsRune("◀↑↓", row[0]) {
					row = row[1:]
				}
				return strings.TrimSpace(string(row))
			}
		}
	}
	return ""
}

// HighlightedRows are the rows with a cell drawn in reverse.
func (p *testPane) HighlightedRows() []string {
	rows := p.Rows()
	var highlighted []string
	for _, y := range p.highlightedYs() {
		highlighted = append(highlighted, rows[y])
	}
	return highlighted
}

// highlightedYs are the indexes of the rows with a cell drawn in reverse, as last drawn.
func (p *testPane) highlightedYs() []int {
	var ys []int
	for y, row := range p.model.frame.screen.rows {
		if slices.ContainsFunc(row, func(c cell) bool { return c.attr&Reverse != 0 }) {
			ys = append(ys, y)
		}
	}
	return ys
}

// AttrOf is how the first cell of part on row y is drawn.
func (p *testPane) AttrOf(y int, part string) Attr {
	p.t.Helper()
	row := p.Rows()[y]
	at := strings.Index(row, part)
	if at < 0 {
		p.t.Fatalf("no %q on row %d: %q", part, y, row)
	}
	return p.model.frame.screen.rows[y][DisplayWidth(row[:at])].attr
}

// Cursor is where the frame puts the terminal's cursor, column then row.
func (p *testPane) Cursor() (int, int) {
	p.Rows()
	return p.model.frame.screen.CursorX, p.model.frame.screen.CursorY
}

func (p *testPane) Title() string {
	p.Rows()
	return p.model.title
}

// rowWith is the first of rows that holds part.
func rowWith(t *testing.T, rows []string, part string) int {
	t.Helper()
	for y, row := range rows {
		if strings.Contains(row, part) {
			return y
		}
	}
	t.Fatalf("no row holds %q:\n%s", part, strings.Join(rows, "\n"))
	return -1
}

func contains(parts ...string) func(string) bool {
	return func(text string) bool {
		for _, part := range parts {
			if !strings.Contains(text, part) {
				return false
			}
		}
		return true
	}
}

// The mouse reports an xterm sends for these, at column 10 of row 5.
const (
	wheelUp   = "\x1b[<64;10;5M"
	wheelDown = "\x1b[<65;10;5M"
)
