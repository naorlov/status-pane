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
	"golang.org/x/sys/unix"
)

// Child is a program running in a pseudo-terminal, with the screen it has drawn there.
type Child struct {
	process  *os.Process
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
	return attach(cmd.Process, terminal, width, height), nil
}

// Handover lets the program's terminal outlive an exec of this process, and returns what Adopt then
// takes: the terminal's file descriptor and the program's pid. The program stays this process's child.
func (c *Child) Handover() (fd uintptr, pid int) {
	fd = c.terminal.Fd()
	unix.FcntlInt(fd, unix.F_SETFD, 0)
	return fd, c.process.Pid
}

// Adopt follows a program started before this process was exec'd, on the terminal Handover left open.
// Its screen starts blank, so the program is told the terminal was resized, to draw it again.
func Adopt(fd uintptr, pid, width, height int) (*Child, error) {
	unix.CloseOnExec(int(fd))
	process, err := os.FindProcess(pid)
	if err != nil {
		return nil, err
	}
	terminal := os.NewFile(fd, "pty")
	pty.Setsize(terminal, &pty.Winsize{Cols: uint16(width), Rows: uint16(height)})
	syscall.Kill(-pid, syscall.SIGWINCH)
	return attach(process, terminal, width, height), nil
}

func attach(process *os.Process, terminal *os.File, width, height int) *Child {
	c := &Child{process: process, terminal: terminal, screen: cvt.NewSafeEmulator(width, height), exited: make(chan struct{}), input: make(chan func(), 1024)}
	// Keys, and the screen's answers to the program's queries, go back to the program.
	go io.Copy(terminal, c.screen)
	go func() {
		for send := range c.input {
			send()
		}
	}()
	go func() {
		io.Copy(c.screen, terminal)
		process.Wait()
		c.screen.Close()
		close(c.exited)
	}()
	return c
}

// Exited is closed once the program has exited.
func (c *Child) Exited() <-chan struct{} { return c.exited }

func (c *Child) PID() int { return c.process.Pid }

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

// SendMouse sends a mouse event to the program, at a cell of its screen, encoded for the mouse modes it
// has turned on; nothing reaches it while it has none on.
func (c *Child) SendMouse(event uv.MouseEvent) { c.send(func() { c.screen.SendMouse(event) }) }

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
		pid := c.process.Pid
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
