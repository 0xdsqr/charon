// Package term runs programs in terminals: a shell on this Mac, or ssh to
// another machine.
package term

import (
	"cmp"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/0xdsqr/charon/internal/vt"
	"github.com/0xdsqr/gesso/input"
)

// Session is a program in a terminal. Its methods may be called from any
// goroutine.
type Session struct {
	mu    sync.Mutex // guards vt
	vt    *vt.Terminal
	look  Look
	pty   *os.File
	cmd   *exec.Cmd
	done  chan struct{} // closed when the program has ended
	fresh bool          // changed was called and Read has not been since

	out struct {
		sync.Mutex
		sync.Cond
		waiting []byte
		closed  bool
	}
}

// Shell is the command for the user's own shell on this Mac.
func Shell() *exec.Cmd {
	sh := cmp.Or(os.Getenv("SHELL"), "/bin/zsh")
	cmd := exec.Command(sh)
	cmd.Args[0] = "-" + filepath.Base(sh) // a login shell
	cmd.Dir, _ = os.UserHomeDir()
	return cmd
}

// SSH is the command for a shell on another machine. host is as the user's
// ssh configuration knows it. Machines that accept COLORTERM learn from it that
// they can use every colour; ssh passes TERM on by itself.
func SSH(host string) *exec.Cmd {
	return exec.Command("/usr/bin/ssh", "-t", "-o", "ServerAliveInterval=15", "-o", "SendEnv=COLORTERM", "--", host)
}

// environ is what programs in the terminal see. Apps opened from the Finder
// have little in theirs.
func environ() []string {
	env := os.Environ()
	set := func(name, value string, force bool) {
		if _, ok := os.LookupEnv(name); force || !ok {
			env = append(env, name+"="+value) // the last one counts
		}
	}
	// The name every machine knows; xterm-ghostty is only on some.
	set("TERM", "xterm-256color", true)
	set("COLORTERM", "truecolor", true)
	set("TERM_PROGRAM", "Charon", true)
	set("LANG", "en_US.UTF-8", false)
	if u, err := user.Current(); err == nil {
		set("USER", u.Username, false)
		set("LOGNAME", u.Username, false)
	}
	return env
}

// Start runs cmd. It calls changed when there is something new to draw, once
// until the next Read, and ended when the program has ended, both on other
// goroutines.
func Start(cmd *exec.Cmd, cols, rows int, look Look, changed func(), ended func(error)) (*Session, error) {
	s := &Session{cmd: cmd, look: look, done: make(chan struct{})}
	s.out.L = &s.out.Mutex
	var err error
	if s.vt, err = vt.New(cols, rows, look.Look, s.send); err != nil {
		return nil, err
	}
	cmd.Env = environ()
	if s.pty, err = start(cmd, size{rows: uint16(rows), cols: uint16(cols)}); err != nil {
		s.vt.Close()
		return nil, err
	}
	go s.writeAll()
	go func() {
		s.readAll(changed)
		err := cmd.Wait()
		close(s.done)
		s.stopWriting()
		_ = s.pty.Close()
		ended(err)
	}()
	return s, nil
}

func (s *Session) readAll(changed func()) {
	buf := make([]byte, 64<<10)
	for {
		n, err := s.pty.Read(buf)
		if n > 0 {
			s.mu.Lock()
			tell := false
			if s.vt != nil {
				_, _ = s.vt.Write(buf[:n])
				tell, s.fresh = !s.fresh, true
			}
			s.mu.Unlock()
			if tell {
				changed()
			}
		}
		if err != nil {
			return
		}
	}
}

// send queues b for the program. It never blocks: the program may be waiting
// for us to read before it reads.
func (s *Session) send(b []byte) {
	if len(b) == 0 {
		return
	}
	s.out.Lock()
	s.out.waiting = append(s.out.waiting, b...)
	s.out.Unlock()
	s.out.Signal()
}

func (s *Session) stopWriting() {
	s.out.Lock()
	s.out.closed = true
	s.out.Unlock()
	s.out.Signal()
}

func (s *Session) writeAll() {
	for {
		s.out.Lock()
		for len(s.out.waiting) == 0 && !s.out.closed {
			s.out.Wait()
		}
		b := s.out.waiting
		s.out.waiting = nil
		closed := s.out.closed
		s.out.Unlock()
		if closed {
			return
		}
		if _, err := s.pty.Write(b); err != nil {
			return
		}
	}
}

// Close ends the program and frees the terminal.
func (s *Session) Close() {
	select {
	case <-s.done:
	default:
		_ = syscall.Kill(-s.cmd.Process.Pid, syscall.SIGHUP) // as when a window closes
		time.AfterFunc(2*time.Second, func() { _ = s.cmd.Process.Kill() })
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.vt != nil {
		s.vt.Close()
		s.vt = nil
	}
}

// Look is how the session looks.
func (s *Session) Look() Look { return s.look }

// with runs fn with the terminal, unless it is closed.
func (s *Session) with(fn func(v *vt.Terminal)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.vt != nil {
		fn(s.vt)
	}
}

// Read brings the picture up to date and passes it to fn, which may keep it
// until the next Read.
func (s *Session) Read(fn func(rows []vt.Row, c vt.Cursor)) {
	s.with(func(v *vt.Terminal) {
		s.fresh = false
		v.Update()
		fn(v.Rows(), v.Cursor())
	})
}

// Resize changes the size. The cell's is in pixels.
func (s *Session) Resize(cols, rows, cellWidth, cellHeight int) {
	s.with(func(v *vt.Terminal) {
		if c, r := v.Size(); c == cols && r == rows {
			return
		}
		v.Resize(cols, rows, cellWidth, cellHeight)
		ws := size{uint16(rows), uint16(cols), uint16(cols * cellWidth), uint16(rows * cellHeight)}
		_ = ioctl(s.pty, setSize, unsafe.Pointer(&ws))
	})
}

// Title is what the program calls itself, or "".
func (s *Session) Title() (title string) {
	s.with(func(v *vt.Terminal) { title = v.Title() })
	return title
}

// Key sends a key to the program and reports whether it meant anything.
func (s *Session) Key(ev input.Event) (sent bool) {
	s.with(func(v *vt.Terminal) {
		b := v.Key(ev, s.look.OptionAsAlt)
		if sent = len(b) > 0; sent {
			if ev.Kind == input.KeyDown {
				v.Unselect()
				v.ScrollToEnd()
			}
			s.send(b)
		}
	})
	return sent
}

// Paste sends text to the program as pasted.
func (s *Session) Paste(text string) {
	s.with(func(v *vt.Terminal) {
		v.ScrollToEnd()
		s.send(v.Paste(text))
	})
}

// Selected returns the selected text, or "".
func (s *Session) Selected() (text string) {
	s.with(func(v *vt.Terminal) { text, _ = v.Selected() })
	return text
}

// Mouse is the left button doing what p says, at x and y cells from the top
// left. It selects text, or goes to a program that asked for the mouse unless
// Shift is held.
func (s *Session) Mouse(p vt.Phase, x, y float64, m input.Modifiers) {
	s.with(func(v *vt.Terminal) {
		if v.WantsMouse() && m&input.Shift == 0 {
			s.send(v.Mouse(p, vt.Left, p != vt.Release, x, y, m))
			return
		}
		v.Select(p, x, y)
	})
}

// Scroll scrolls by some lines, back if they are negative, with the mouse at
// x and y.
func (s *Session) Scroll(lines int, x, y float64, m input.Modifiers) {
	s.with(func(v *vt.Terminal) {
		b, key, code := vt.ScrollDown, input.KeyArrowDown, input.CodeArrowDown
		n := lines
		if lines < 0 {
			b, key, code, n = vt.ScrollUp, input.KeyArrowUp, input.CodeArrowUp, -lines
		}
		switch {
		case v.WantsMouse():
			for range n {
				s.send(v.Mouse(vt.Press, b, false, x, y, m))
			}
		case v.AlternateScreen():
			// Pagers and editors that know no mouse scroll with the arrows.
			for range n {
				s.send(v.Key(input.Event{Kind: input.KeyDown, Key: key, Code: code}, false))
			}
		default:
			v.Scroll(lines)
		}
	})
}

// Failure says why a program ended, or "" if it ended well.
func Failure(err error) string {
	if err == nil {
		return ""
	}
	return strings.TrimPrefix(err.Error(), "exit status ")
}
