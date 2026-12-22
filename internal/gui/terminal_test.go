package gui

import (
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/0xdsqr/charon/internal/term"
	"github.com/0xdsqr/charon/internal/vt"
	"github.com/0xdsqr/gesso/geom"
	"github.com/0xdsqr/gesso/input"
)

// shows draws until the terminal shows want.
func (d *driver) shows(name, want string) {
	d.t.Helper()
	var got string
	for range 500 {
		d.root.Draw(d.c)
		var b strings.Builder
		if s := d.current; s != nil && s.host == name && s.term != nil && s.term.grid != nil {
			for _, r := range s.term.grid.rows {
				for _, c := range r.Cells {
					b.WriteString(c.Text)
				}
				b.WriteByte('\n')
			}
		}
		if got = b.String(); strings.Contains(got, want) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	d.t.Fatalf("no %q in\n%s", want, got)
}

func TestTerminal(t *testing.T) {
	if os.Getenv(vt.Library) == "" {
		t.Skip(vt.Library + " does not say where libghostty-vt is")
	}
	d := start(t, `{"machines":{"gateway":{"open":"terminal"},"studio":{}}}`)
	var ran []string
	ended := make(chan error, 1)
	d.b.Terminal = func(cmd *exec.Cmd, changed func(), _ func(error)) (*term.Session, error) {
		ran = cmd.Args
		return term.Start(exec.Command("/bin/sh", "-c", "echo up; read x; echo \"<$x>\"; read y; stty size; exit 4"), 80, 24, term.DefaultLook(), changed, func(err error) { ended <- err })
	}
	d.click("machine:gateway")
	d.click("open:Terminal")
	if len(ran) == 0 || ran[len(ran)-1] != "gateway" {
		t.Fatalf("ran %q", ran)
	}
	d.shows("gateway", "up")
	if d.root.FocusedKey() != terminalKey {
		t.Errorf("%q has the keyboard", d.root.FocusedKey())
	}
	d.typed("hi")
	d.send(input.Event{Kind: input.KeyDown, Key: input.KeyEnter, Code: input.CodeEnter, Text: "\r"})
	d.shows("gateway", "<hi>")

	// It goes on while another machine is looked at.
	d.click("machine:studio")
	if d.root.Find(terminalKey) != nil {
		t.Error("the terminal is still there")
	}
	d.click("session:1")
	d.shows("gateway", "<hi>")

	// Copy what is selected, and paste.
	r := d.root.Find(terminalKey).Frame()
	g := d.current.term.grid
	at := func(x, y float32) geom.Point {
		return geom.Point{X: r.X + terminalPad + x*g.w, Y: r.Y + terminalPad + y*g.h}
	}
	d.send(input.Event{Kind: input.MouseDown, Pos: at(.1, .5), Clicks: 1},
		input.Event{Kind: input.MouseMove, Pos: at(1.9, .5)},
		input.Event{Kind: input.MouseUp, Pos: at(1.9, .5), Clicks: 1},
		input.Event{Kind: input.KeyDown, Key: 'c', Code: input.CodeC, Mods: input.Command})
	if d.clip != "up" {
		t.Errorf("copied %q", d.clip)
	}
	d.send(input.Event{Kind: input.KeyDown, Key: input.KeyEnter, Code: input.CodeEnter, Text: "\r"})
	cols, rows := g.fit(r.W-2*terminalPad, r.H-2*terminalPad)
	if cols < 80 || rows < 24 {
		t.Errorf("only %d by %d", cols, rows)
	}
	if err := <-ended; term.Failure(err) != "4" {
		t.Errorf("ended with %v", err)
	}
	d.click("terminal-close")
	if len(d.sessions) != 0 {
		t.Error("did not close")
	}
}

func TestTerminalThatCannotStart(t *testing.T) {
	d := start(t, `{"machines":{"gateway":{"open":"terminal"}}}`)
	d.b.Terminal = func(*exec.Cmd, func(), func(error)) (*term.Session, error) { return nil, errors.New("no") }
	d.click("open:Terminal")
	d.root.Draw(d.c)
	d.click("terminal-close")
	if len(d.sessions) != 0 {
		t.Error("did not close")
	}
}
