package gui

import (
	"strings"
	"testing"

	"github.com/0xdsqr/charon/internal/keys"
	"github.com/0xdsqr/gesso/geom"
	"github.com/0xdsqr/gesso/input"
)

// blocks are the ids of those in the window, from the left, with a star on
// the one that has the keyboard.
func (d *driver) blocks() string {
	d.root.Draw(d.c)
	if d.current == nil {
		return ""
	}
	var out []string
	last := float32(-1)
	for _, b := range d.current.blocks {
		s := strings.TrimPrefix(b.key(), "block:")
		if b == d.current.focus {
			s += "*"
		}
		if n := d.root.Find(b.key() + ":head"); n != nil {
			if n.Frame().X <= last {
				d.t.Errorf("block %s is out of order", s)
			}
			last = n.Frame().X
		}
		out = append(out, s)
	}
	return strings.Join(out, " ")
}

func TestBlocks(t *testing.T) {
	d := start(t, `{"machines":{"studio":{}}}`)
	d.broken()
	want := func(blocks string) {
		t.Helper()
		if got := d.blocks(); got != blocks {
			t.Errorf("blocks %q, want %q", got, blocks)
		}
	}
	d.Do(keys.NewTerminal) // starts a session, as there is none
	want("1*")
	if d.root.Find("block:1:head") != nil {
		t.Error("a block that is alone needs no head")
	}
	d.Do(keys.NewTerminal)
	want("1 2*")
	d.Do(keys.NewTerminalLeft)
	want("1 3* 2")
	d.Do(keys.PreviousBlock)
	want("1* 3 2")
	d.Do(keys.PreviousBlock)
	want("1 3 2*")
	d.Do(keys.NextBlock)
	want("1* 3 2")
	d.Do(keys.NewScreenLeft)
	want("4* 1 3 2")
	d.Do(keys.NewScreen) // it is there already
	want("4* 1 3 2")
	if len(d.sessions) != 1 || len(d.screens) != 1 {
		t.Errorf("%d sessions, %d screens", len(d.sessions), len(d.screens))
	}

	d.click("block:3:head")
	want("4 1 3* 2")
	d.click("block:1:close")
	want("4 3* 2")
	d.Do(keys.CloseBlock)
	want("4 2*")
	d.click("machine:studio")
	if d.screens[0].closed != 1 {
		t.Error("the screen goes on while nobody looks")
	}
	d.click("session:1")
	want("4 2*")
	if len(d.screens) != 2 {
		t.Error("the screen did not come back")
	}
	d.Do(keys.CloseBlock)
	want("4*")
	d.Do(keys.CloseBlock)
	want("")
	if len(d.sessions) != 0 || d.screens[1].closed != 1 {
		t.Error("the session outlived its blocks")
	}
}

func TestAddBlockFromTheBar(t *testing.T) {
	d := start(t, `{"machines":{"studio":{}}}`)
	d.broken()
	d.click("open:Terminal")
	d.click("add-block")
	d.click("machine-menu:1")
	if got := d.blocks(); got != "1 2*" || d.current.focus.kind != screenKind {
		t.Errorf("blocks %q", got)
	}
}

func TestDragDivider(t *testing.T) {
	d := start(t, `{"machines":{"studio":{}}}`)
	d.click("open:Screen")
	d.broken()
	d.Do(keys.NewTerminal)
	d.root.Draw(d.c)
	width := func(id string) float32 { return d.root.Find("block:" + id + ":head").Frame().W }
	if a, b := width("1"), width("2"); a-b > 1 || b-a > 1 {
		t.Errorf("they start %v and %v wide", a, b)
	}
	f := d.root.Find("block:1:divider").Frame()
	at := func(x float32) geom.Point { return geom.Point{X: x, Y: f.Y + 200} }
	both := width("1") + width("2")
	d.send(input.Event{Kind: input.MouseDown, Pos: at(f.X + f.W/2), Clicks: 1})
	for _, c := range []struct{ to, want float32 }{{f.X + f.W/2 - 100, both/2 - 100}, {0, narrowest}, {5000, both - narrowest}} {
		d.send(input.Event{Kind: input.MouseMove, Pos: at(c.to)})
		if w := width("1"); w-c.want > 1 || c.want-w > 1 {
			t.Errorf("dragged to %v it is %v wide, want %v", c.to, w, c.want)
		}
		if s := d.screens[0].at.W; s != width("1") {
			t.Errorf("the screen is %v wide in a block of %v", s, width("1"))
		}
	}
	d.send(input.Event{Kind: input.MouseUp, Pos: at(5000), Clicks: 1})
}
