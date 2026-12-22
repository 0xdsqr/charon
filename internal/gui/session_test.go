package gui

import (
	"errors"
	"os"
	"os/exec"
	"testing"

	"github.com/0xdsqr/charon/internal/config"
	"github.com/0xdsqr/charon/internal/keys"
	"github.com/0xdsqr/charon/internal/term"
	"github.com/0xdsqr/gesso/geom"
	"github.com/0xdsqr/gesso/input"
)

// broken makes every terminal fail to start; its session stays to say so.
func (d *driver) broken() {
	d.b.Terminal = func(*exec.Cmd, func(), func(error)) (*term.Session, error) { return nil, errors.New("no") }
}

func (d *driver) listed(keys ...string) {
	d.t.Helper()
	d.root.Draw(d.c)
	last := float32(-1)
	for _, k := range keys {
		n := d.root.Find(k)
		if n == nil {
			d.t.Fatalf("%s is not in the sidebar", k)
		}
		if y := n.Frame().Y; y <= last {
			d.t.Errorf("%s is out of order", k)
		} else {
			last = y
		}
	}
}

func TestSessionsUnderHosts(t *testing.T) {
	d := start(t, `{"machines":{"gateway":{},"studio":{}}}`)
	d.broken()
	d.click("new:studio")
	d.click("machine-menu:0")
	d.click("new:gateway")
	d.click("machine-menu:1") // no screen on Linux
	d.click("machine-menu:2") // no chat yet
	if len(d.sessions) != 1 {
		t.Fatalf("%d sessions", len(d.sessions))
	}
	d.click("machine-menu:0")
	d.open(d.find("gateway"), terminalKind)
	d.listed("machine:gateway", "session:2", "session:3", "machine:studio", "session:1")
	if d.current.id != 3 || d.selected != "gateway" {
		t.Errorf("shows %d on %s", d.current.id, d.selected)
	}

	// Closing one shows its neighbour, and then the host.
	d.click("close")
	if d.current == nil || d.current.id != 2 {
		t.Errorf("shows %+v", d.current)
	}
	d.press(input.ButtonRight, "session:1")
	d.click("machine-menu:2")
	if d.current == nil || d.current.id != 2 || len(d.sessions) != 1 {
		t.Error("closing another session changed the window")
	}
	d.hover("session:2")
	d.click("session:2:close")
	if d.current != nil || d.root.Find("open:Terminal") == nil {
		t.Error("does not show the host")
	}
}

func TestSessionsOutliveTheirHostsNames(t *testing.T) {
	d := start(t, `{"machines":{"studio":{}}}`)
	d.broken()
	if err := d.store.Put("", config.Machine{Name: "gateway", Host: "gateway", Open: config.Terminal}); err != nil {
		t.Fatal(err)
	}
	d.Refresh()
	d.root.Draw(d.c)
	d.click("machine:gateway")
	d.click("open:Terminal")
	d.press(input.ButtonRight, "machine:gateway")
	d.click("machine-menu:4")
	d.click("form-name")
	d.typed("2")
	d.click("form-ok")
	d.listed("machine:gateway2", "session:1", "machine:studio")
	if d.current == nil || d.selected != "gateway2" {
		t.Error("renaming the host left its session")
	}

	// Taken out of the configuration, a host stays while something is open.
	d.click("machine:studio")
	d.click("open:Terminal")
	if err := os.WriteFile(d.store.Config, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	d.Refresh()
	d.want("gateway2", "studio")
	d.root.Draw(d.c)
	d.click("close")
	d.Refresh()
	d.want("gateway2")

	d.root.Draw(d.c)
	d.press(input.ButtonRight, "machine:gateway2")
	d.click("machine-menu:7")
	d.click("remove-ok")
	d.want()
	if len(d.sessions) != 0 {
		t.Error("removing the host left its session")
	}
}

func TestRenameSession(t *testing.T) {
	d := start(t, `{"machines":{"gateway":{}}}`)
	d.broken()
	d.click("open:Terminal")
	d.open(d.find("gateway"), terminalKind)
	s, other := d.sessions[0], d.sessions[1]
	key := func(k input.Key) { d.send(input.Event{Kind: input.KeyDown, Key: k}) }
	rename := func(typed string) {
		t.Helper()
		d.press(input.ButtonRight, "session:1")
		d.click("machine-menu:0")
		d.typed(typed)
	}
	want := func(name string) {
		t.Helper()
		if s.title() != name || d.rename != nil {
			t.Errorf("called %q, want %q; still typing: %v", s.title(), name, d.rename != nil)
		}
	}
	if s.name == "" || s.name == other.name {
		t.Errorf("they start as %q and %q", s.name, other.name)
	}
	rename("logs")
	key(input.KeyEnter)
	want("logs")
	if d.current != other {
		t.Error("renaming a session showed it")
	}
	rename("x")
	key(input.KeyEscape)
	want("logs")
	rename("web")
	d.click("machine:gateway") // going elsewhere keeps it
	want("web")
	rename("")
	key(input.KeyBackspace)
	key(input.KeyEnter)
	want("Terminal")
	if s.name != "" {
		t.Error("an empty name was kept")
	}

	f := d.root.Find("session:1").Frame()
	p := geom.Point{X: f.X + f.W/2, Y: f.Y + f.H/2}
	for n := range 2 {
		d.send(input.Event{Kind: input.MouseDown, Pos: p, Clicks: n + 1}, input.Event{Kind: input.MouseUp, Pos: p, Clicks: n + 1})
	}
	d.typed("twice")
	key(input.KeyEnter)
	want("twice")
}

func TestSettle(t *testing.T) {
	d := start(t, `{"machines":{"gateway":{},"studio":{}}}`)
	d.broken()
	for range 3 {
		d.open(d.find("gateway"), terminalKind)
	}
	d.open(d.find("studio"), screenKind)
	d.root.Draw(d.c)

	d.Do(keys.SettleSession)
	if d.current != nil || d.selected != "studio" || d.screens[0].closed != 1 {
		t.Error("the settled screen is still in the window")
	}
	d.hover("session:2")
	d.click("session:2:settle")
	d.listed("machine:gateway", "session:1", "session:3", "machine:studio", "settled")
	if d.root.Find("session:2") != nil || d.root.Find("session:4") != nil {
		t.Error("settled sessions are listed before they are asked for")
	}
	d.click("settled")
	d.listed("settled", "session:2", "session:4") // the last one first

	d.click("session:1")
	d.click("settle")
	if d.current == nil || d.current.id != 3 {
		t.Error("the one beside it did not take its place")
	}
	d.click("session:4")
	if d.current == nil || d.current.id != 4 || len(d.screens) != 2 {
		t.Error("the screen did not come back")
	}
	d.listed("machine:gateway", "session:3", "machine:studio", "session:4", "settled", "session:1", "session:2")

	// A settled session can be closed for good, and keeps its host.
	d.click("session:2:close")
	if err := os.WriteFile(d.store.Config, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	d.Do(keys.CloseSession)
	d.click("session:3")
	d.Do(keys.CloseSession)
	d.Refresh()
	d.want("gateway")
	d.root.Draw(d.c)
	d.click("session:1")
	d.Do(keys.CloseSession)
	d.Refresh()
	d.want()
}
