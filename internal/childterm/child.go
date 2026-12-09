// Package childterm runs a program in a pseudo-terminal of its own and keeps its screen, as a
// terminal emulator would, for the pane to draw and send keys to.
package childterm

import (
	"io"
	"os"
	"os/exec"
	"sync"
	"syscall"
	"time"

	"charm.land/cvt"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/creack/pty"
)

// Child is a program running in a pseudo-terminal, with the screen it has drawn there.
type Child struct {
	cmd      *exec.Cmd
	terminal *os.File
	screen   *cvt.SafeEmulator
	exited   chan struct{}
	endOnce  sync.Once
	// What is sent to the program, in order: the emulator's pipe blocks until the program side reads.
	input chan func()
}

// Start runs cmd in a pseudo-terminal of width by height cells, as the leader of a session of its own.
func Start(cmd *exec.Cmd, width, height int) (*Child, error) {
	terminal, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: uint16(width), Rows: uint16(height)})
	if err != nil {
		return nil, err
	}
	c := &Child{cmd: cmd, terminal: terminal, screen: cvt.NewSafeEmulator(width, height), exited: make(chan struct{}), input: make(chan func(), 1024)}
	// Keys, and the screen's answers to the program's queries, go back to the program.
	go io.Copy(terminal, c.screen)
	go func() {
		for send := range c.input {
			send()
		}
	}()
	go func() {
		io.Copy(c.screen, terminal)
		cmd.Wait()
		c.screen.Close()
		close(c.exited)
	}()
	return c, nil
}

// Exited is closed once the program has exited.
func (c *Child) Exited() <-chan struct{} { return c.exited }

func (c *Child) PID() int { return c.cmd.Process.Pid }

func (c *Child) Size() (width, height int) { return c.screen.Width(), c.screen.Height() }

// Resize gives the screen, and the program's terminal, another size.
func (c *Child) Resize(width, height int) {
	if w, h := c.Size(); w == width && h == height {
		return
	}
	c.screen.Resize(width, height)
	pty.Setsize(c.terminal, &pty.Winsize{Cols: uint16(width), Rows: uint16(height)})
}

// CellAt is a copy of the screen's cell at x, y, or nil off the screen.
func (c *Child) CellAt(x, y int) *uv.Cell { return c.screen.CellAt(x, y) }

// Cursor is where the program's cursor is, and whether it has hidden it.
func (c *Child) Cursor() (x, y int, hidden bool) {
	position := c.screen.CursorPosition()
	return position.X, position.Y, c.screen.CursorHidden()
}

// SendKey sends a key to the program, encoded for the modes it has turned on.
func (c *Child) SendKey(key uv.KeyPressEvent) { c.send(func() { c.screen.SendKey(key) }) }

// Paste sends text to the program as pasted.
func (c *Child) Paste(text string) { c.send(func() { c.screen.Paste(text) }) }

func (c *Child) send(input func()) {
	select {
	case <-c.exited:
	case c.input <- input:
	}
}

// End hangs up the program's terminal, and kills the program if it is still running a moment later.
func (c *Child) End() {
	c.endOnce.Do(func() {
		pid := c.cmd.Process.Pid
		syscall.Kill(-pid, syscall.SIGHUP)
		select {
		case <-c.exited:
		case <-time.After(2 * time.Second):
			syscall.Kill(-pid, syscall.SIGKILL)
			<-c.exited
		}
		c.terminal.Close()
	})
}
